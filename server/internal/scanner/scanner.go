package scanner

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TheRudin/Kalenda/server/internal/db"
	"github.com/TheRudin/Kalenda/server/internal/db/sqlcgen"
	"github.com/TheRudin/Kalenda/server/internal/metadata"
	"github.com/fsnotify/fsnotify"
	"github.com/google/uuid"
)

var (
	videoExtensions = map[string]bool{
		".mkv":  true,
		".mp4":  true,
		".m4v":  true,
		".mov":  true,
		".webm": true,
		".ts":   true,
	}
	subtitleExtensions = map[string]string{
		".srt": "subrip",
		".ass": "ass",
		".ssa": "ssa",
		".vtt": "webvtt",
	}
	episodePattern     = regexp.MustCompile(`(?i)^(.+?)[ ._-]+S(\d{1,2})E(\d{1,3})`)
	altEpisodePattern  = regexp.MustCompile(`(?i)^(.+?)[ ._-]+(\d{1,2})x(\d{1,3})`)
	seasonDirPattern   = regexp.MustCompile(`(?i)^(?:season|staffel|s)[ ._-]*(\d{1,2})$`)
	onlyEpisodePattern = regexp.MustCompile(`(?i)^S(\d{1,2})E(\d{1,3})`)
	yearPattern        = regexp.MustCompile(`\((\d{4})\)|[ ._](19\d{2}|20\d{2})[ ._]`)
)

// ScanStats summarizes the outcome of a library scan.
type ScanStats struct {
	Running     bool   `json:"running"`
	TotalFiles  int    `json:"total_files"`
	Processed   int    `json:"processed"`
	Scanned     int    `json:"scanned"`
	Skipped     int    `json:"skipped"`
	Errors      int    `json:"errors"`
	Subtitles   int    `json:"subtitles"`
	CurrentFile string `json:"current_file,omitempty"`
}

// Scanner watches media directories via fsnotify and probes files using a parallel ffprobe worker pool.
type Scanner struct {
	store           *db.Store
	scraper         *metadata.Scraper
	mediaDirs       []string
	imageCacheDir   string
	workers         int
	enableTrickplay bool
	logger          *slog.Logger

	trickplaySem chan struct{}
	scanning     atomic.Bool
	statusMu     sync.RWMutex
	lastStatus   ScanStats
}

// New creates a Scanner instance with bounded concurrency and crash-safe background scanning.
func New(store *db.Store, scraper *metadata.Scraper, mediaDirs []string, imageCacheDir string, workers int, enableTrickplay bool, logger *slog.Logger) *Scanner {
	if workers < 1 {
		workers = 4
	}
	if workers > 4 {
		workers = 4 // Protect HDD NAS / Unraid arrays & Docker pids-limit from I/O storms
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Scanner{
		store:           store,
		scraper:         scraper,
		mediaDirs:       mediaDirs,
		imageCacheDir:   imageCacheDir,
		workers:         workers,
		enableTrickplay: enableTrickplay,
		logger:          logger,
		trickplaySem:    make(chan struct{}, 1),
	}
}

// Status returns a live snapshot of the current or most recent library scan.
func (s *Scanner) Status() ScanStats {
	s.statusMu.RLock()
	defer s.statusMu.RUnlock()
	st := s.lastStatus
	st.Running = s.scanning.Load()
	return st
}

// StartAsync launches a single-flight background scan + metadata enrichment safely with panic recovery.
// Returns true if a new scan started, or false if a scan is already running.
func (s *Scanner) StartAsync() bool {
	if !s.scanning.CompareAndSwap(false, true) {
		return false
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				s.logger.Error("recovered panic in background media scan", "panic", r)
			}
			s.scanning.Store(false)
			s.statusMu.Lock()
			s.lastStatus.Running = false
			s.lastStatus.CurrentFile = ""
			s.statusMu.Unlock()
		}()
		stats, err := s.runScanLocked(context.Background())
		if err != nil {
			s.logger.Warn("background scan error", "err", err)
		} else {
			s.logger.Info("background media scan complete",
				"scanned", stats.Scanned, "skipped", stats.Skipped, "errors", stats.Errors, "subtitles", stats.Subtitles)
		}
		if s.scraper != nil {
			s.statusMu.Lock()
			s.lastStatus.CurrentFile = "Lade Cover & Metadaten…"
			s.statusMu.Unlock()
			enriched, failed := s.scraper.EnrichMissing(context.Background())
			if enriched > 0 || failed > 0 {
				s.logger.Info("background metadata enrichment complete", "enriched", enriched, "failed", failed)
			}
		}
	}()
	return true
}

// ScanAll walks all configured media directories and probes new or modified media files in parallel.
// Enforces single-flight execution so overlapping scans can never exhaust CPU, RAM, or pids-limit.
func (s *Scanner) ScanAll(ctx context.Context) (ScanStats, error) {
	if !s.scanning.CompareAndSwap(false, true) {
		return s.Status(), nil
	}
	defer func() {
		s.scanning.Store(false)
		s.statusMu.Lock()
		s.lastStatus.Running = false
		s.lastStatus.CurrentFile = ""
		s.statusMu.Unlock()
	}()
	return s.runScanLocked(ctx)
}

func (s *Scanner) runScanLocked(ctx context.Context) (ScanStats, error) {
	var files []string
	for _, root := range s.mediaDirs {
		if _, err := os.Stat(root); err != nil {
			continue
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if videoExtensions[ext] {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			s.logger.Warn("walk media dir failed", "dir", root, "err", err)
		}
	}

	s.statusMu.Lock()
	s.lastStatus = ScanStats{
		Running:    true,
		TotalFiles: len(files),
	}
	s.statusMu.Unlock()

	jobs := make(chan string, len(files))
	for _, f := range files {
		jobs <- f
	}
	close(jobs)

	var (
		mu    sync.Mutex
		stats = ScanStats{Running: true, TotalFiles: len(files)}
		wg    sync.WaitGroup
	)

	workerCount := s.workers
	if len(files) < workerCount && len(files) > 0 {
		workerCount = len(files)
	}

	for range workerCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					s.logger.Error("recovered panic in scanner worker", "panic", r)
				}
			}()
			for path := range jobs {
				if ctx.Err() != nil {
					return
				}
				s.statusMu.Lock()
				s.lastStatus.CurrentFile = filepath.Base(path)
				s.statusMu.Unlock()

				scanned, subs, err := s.ScanFile(ctx, path)
				mu.Lock()
				stats.Processed++
				if err != nil {
					stats.Errors++
					s.logger.Warn("scan file failed", "path", path, "err", err)
				} else if scanned {
					stats.Scanned++
					stats.Subtitles += subs
				} else {
					stats.Skipped++
				}
				snapshot := stats
				mu.Unlock()

				s.statusMu.Lock()
				s.lastStatus.Processed = snapshot.Processed
				s.lastStatus.Scanned = snapshot.Scanned
				s.lastStatus.Skipped = snapshot.Skipped
				s.lastStatus.Errors = snapshot.Errors
				s.lastStatus.Subtitles = snapshot.Subtitles
				s.statusMu.Unlock()
			}
		}()
	}

	wg.Wait()
	stats.Running = false
	stats.CurrentFile = ""
	s.statusMu.Lock()
	s.lastStatus = stats
	s.statusMu.Unlock()
	return stats, nil
}

// Watch monitors media directories with fsnotify (inotify on Linux, kqueue on macOS) with write debouncing.
func (s *Scanner) Watch(ctx context.Context) error {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer watcher.Close()

	const maxWatchedDirs = 2048
	watched := 0
	for _, root := range s.mediaDirs {
		if _, err := os.Stat(root); err != nil {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			if watched >= maxWatchedDirs {
				return filepath.SkipAll
			}
			if addErr := watcher.Add(path); addErr != nil {
				s.logger.Warn("fsnotify watch skipped", "dir", path, "err", addErr)
				return nil
			}
			watched++
			return nil
		})
	}
	s.logger.Info("filesystem watcher active", "watched_dirs", watched)

	var (
		debounceMu sync.Mutex
		timers     = make(map[string]*time.Timer)
	)
	scheduleScan := func(filePath string) {
		debounceMu.Lock()
		defer debounceMu.Unlock()
		if t, ok := timers[filePath]; ok {
			t.Reset(2 * time.Second)
			return
		}
		timers[filePath] = time.AfterFunc(2*time.Second, func() {
			defer func() {
				if r := recover(); r != nil {
					s.logger.Error("recovered panic in watch scan callback", "path", filePath, "panic", r)
				}
			}()
			debounceMu.Lock()
			delete(timers, filePath)
			debounceMu.Unlock()
			if ctx.Err() != nil {
				return
			}
			if _, _, err := s.ScanFile(ctx, filePath); err != nil {
				s.logger.Warn("watch scan failed", "path", filePath, "err", err)
			}
		})
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case event, ok := <-watcher.Events:
			if !ok {
				return nil
			}
			if event.Has(fsnotify.Create) || event.Has(fsnotify.Write) || event.Has(fsnotify.Rename) {
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					if watched < maxWatchedDirs {
						if err := watcher.Add(event.Name); err == nil {
							watched++
						}
					}
					continue
				}
				if videoExtensions[strings.ToLower(filepath.Ext(event.Name))] {
					scheduleScan(event.Name)
				}
			}
		case err, ok := <-watcher.Errors:
			if !ok {
				return nil
			}
			s.logger.Warn("fsnotify error", "err", err)
		}
	}
}

// ScanFile probes a single media file idempotently, persists streams + external subtitles, and schedules enrichment.
// Returns (true, externalSubCount, nil) if freshly probed, or (false, 0, nil) if unchanged.
func (s *Scanner) ScanFile(ctx context.Context, filePath string) (bool, int, error) {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return false, 0, err
	}
	stat, err := os.Stat(absPath)
	if err != nil {
		return false, 0, err
	}
	fileSize := stat.Size()
	if fileSize == 0 {
		return false, 0, fmt.Errorf("empty media file: %s", absPath)
	}
	fileMtime := stat.ModTime().Unix()

	// Idempotency check: skip re-probing if file_size and file_mtime are identical
	existing, err := s.store.ReadQueries().GetMediaItemByFilePath(ctx, absPath)
	if err == nil && existing.FileSize == fileSize && existing.FileMtime == fileMtime {
		return false, 0, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, 0, err
	}

	probe, err := runFFprobe(ctx, absPath)
	if err != nil {
		return false, 0, fmt.Errorf("ffprobe %s: %w", absPath, err)
	}

	mediaType, title, seriesTitle, seasonNum, episodeNum, year := parseFilename(absPath)
	durationMs := parseDurationMs(probe.Format.Duration)
	bitrateBps := parseInt64(probe.Format.BitRate)
	container := strings.TrimPrefix(strings.ToLower(filepath.Ext(absPath)), ".")

	var width, height int64
	for _, st := range probe.Streams {
		if st.CodecType == "video" {
			width = int64(st.Width)
			height = int64(st.Height)
			break
		}
	}

	introStart, introEnd, creditsStart := detectChapterMarkers(probe.Chapters)

	itemID := existing.ID
	if itemID == "" {
		itemID = uuid.NewString()
	}

	var seriesID sql.NullString
	if mediaType == "episode" && seriesTitle != "" {
		var resolvedSeries sqlcgen.Series
		err := s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
			found, gErr := q.GetSeriesByTitle(ctx, seriesTitle)
			if gErr == nil {
				resolvedSeries = found
				return nil
			}
			var uErr error
			resolvedSeries, uErr = q.UpsertSeries(ctx, sqlcgen.UpsertSeriesParams{
				ID:        uuid.NewString(),
				Title:     seriesTitle,
				Year:      year,
				FskRating: 12,
			})
			return uErr
		})
		if err == nil {
			seriesID = sql.NullString{String: resolvedSeries.ID, Valid: true}
		}
	}

	externalSubs := discoverExternalSubtitles(absPath)

	var persisted sqlcgen.MediaItem
	err = s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
		var uErr error
		persisted, uErr = q.UpsertMediaItem(ctx, sqlcgen.UpsertMediaItemParams{
			ID:             itemID,
			Type:           mediaType,
			Title:          title,
			Overview:       "",
			Year:           year,
			SeriesID:       seriesID,
			SeasonNumber:   seasonNum,
			EpisodeNumber:  episodeNum,
			FilePath:       absPath,
			FileSize:       fileSize,
			FileMtime:      fileMtime,
			DurationMs:     durationMs,
			BitrateBps:     bitrateBps,
			Width:          width,
			Height:         height,
			Container:      container,
			TmdbID:         0,
			FskRating:      0,
			PosterPath:     "",
			BackdropPath:   "",
			TrickplayPath:  "",
			IntroStartMs:   introStart,
			IntroEndMs:     introEnd,
			CreditsStartMs: creditsStart,
		})
		if uErr != nil {
			return uErr
		}

		if dErr := q.DeleteMediaStreamsByMediaID(ctx, persisted.ID); dErr != nil {
			return dErr
		}

		maxIndex := 0
		for _, st := range probe.Streams {
			if st.CodecType != "video" && st.CodecType != "audio" && st.CodecType != "subtitle" {
				continue
			}
			if st.Index > maxIndex {
				maxIndex = st.Index
			}
			lang := strings.ToLower(strings.TrimSpace(st.Tags["language"]))
			if lang == "" {
				lang = "und"
			}
			_, iErr := q.InsertMediaStream(ctx, sqlcgen.InsertMediaStreamParams{
				ID:           uuid.NewString(),
				MediaID:      persisted.ID,
				StreamIndex:  int64(st.Index),
				StreamType:   st.CodecType,
				Codec:        strings.ToLower(st.CodecName),
				Profile:      st.Profile,
				Language:     lang,
				Title:        st.Tags["title"],
				BitDepth:     int64(detectBitDepth(st)),
				HdrFormat:    detectHDRFormat(st),
				Channels:     int64(st.Channels),
				IsForced:     int64(st.Disposition.Forced),
				IsDefault:    int64(st.Disposition.Default),
				ExternalPath: "",
			})
			if iErr != nil {
				return iErr
			}
		}

		for i, extSub := range externalSubs {
			_, iErr := q.InsertMediaStream(ctx, sqlcgen.InsertMediaStreamParams{
				ID:           uuid.NewString(),
				MediaID:      persisted.ID,
				StreamIndex:  int64(maxIndex + 1 + i),
				StreamType:   "subtitle",
				Codec:        extSub.Codec,
				Profile:      "external",
				Language:     extSub.Language,
				Title:        filepath.Base(extSub.Path),
				BitDepth:     0,
				HdrFormat:    "SDR",
				Channels:     0,
				IsForced:     boolToInt(extSub.IsForced),
				IsDefault:    0,
				ExternalPath: extSub.Path,
			})
			if iErr != nil {
				return iErr
			}
		}
		return nil
	})
	if err != nil {
		return false, 0, err
	}

	if s.enableTrickplay && s.imageCacheDir != "" {
		go func(id, fp string) {
			defer func() {
				if r := recover(); r != nil {
					s.logger.Error("recovered panic in trickplay worker", "panic", r)
				}
			}()
			s.trickplaySem <- struct{}{}
			defer func() { <-s.trickplaySem }()
			s.generateTrickplaySprite(id, fp)
		}(persisted.ID, absPath)
	}

	return true, len(externalSubs), nil
}

// generateTrickplaySprite creates a compact WebP preview sprite sheet for timeline scrubbing with a strict timeout.
func (s *Scanner) generateTrickplaySprite(mediaID, filePath string) {
	if err := os.MkdirAll(s.imageCacheDir, 0o755); err != nil {
		return
	}
	name := fmt.Sprintf("trickplay_%s.webp", mediaID)
	outPath := filepath.Join(s.imageCacheDir, name)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-y", "-hide_banner", "-loglevel", "error",
		"-threads", "1",
		"-skip_frame", "nokey",
		"-i", filePath,
		"-vf", "fps=1/15,scale=160:-1,tile=5x5",
		"-frames:v", "1",
		"-c:v", "libwebp", "-quality", "65",
		outPath,
	)
	if err := cmd.Run(); err != nil {
		return
	}
	_ = s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
		return q.UpdateMediaTrickplay(context.Background(), sqlcgen.UpdateMediaTrickplayParams{
			TrickplayPath: "/api/v1/library/images/" + name,
			ID:            mediaID,
		})
	})
}

type ffprobeOutput struct {
	Streams  []ffprobeStream  `json:"streams"`
	Format   ffprobeFormat    `json:"format"`
	Chapters []ffprobeChapter `json:"chapters"`
}

type ffprobeFormat struct {
	Duration string `json:"duration"`
	BitRate  string `json:"bit_rate"`
}

type ffprobeChapter struct {
	StartTime string            `json:"start_time"`
	EndTime   string            `json:"end_time"`
	Tags      map[string]string `json:"tags"`
}

type ffprobeStream struct {
	Index          int               `json:"index"`
	CodecType      string            `json:"codec_type"`
	CodecName      string            `json:"codec_name"`
	Profile        string            `json:"profile"`
	PixFmt         string            `json:"pix_fmt"`
	Width          int               `json:"width"`
	Height         int               `json:"height"`
	Channels       int               `json:"channels"`
	ColorTransfer  string            `json:"color_transfer"`
	ColorPrimaries string            `json:"color_primaries"`
	BitsPerRaw     string            `json:"bits_per_raw_sample"`
	Tags           map[string]string `json:"tags"`
	Disposition    struct {
		Default int `json:"default"`
		Forced  int `json:"forced"`
	} `json:"disposition"`
	SideDataList []struct {
		SideDataType string `json:"side_data_type"`
		DVProfile    int    `json:"dv_profile"`
	} `json:"side_data_list"`
}

func runFFprobe(ctx context.Context, filePath string) (ffprobeOutput, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, "ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		"-show_chapters",
		filePath,
	)
	out, err := cmd.Output()
	if err != nil {
		return ffprobeOutput{}, err
	}
	var parsed ffprobeOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return ffprobeOutput{}, err
	}
	return parsed, nil
}

func detectBitDepth(st ffprobeStream) int {
	if st.CodecType != "video" {
		return 0
	}
	if b, err := strconv.Atoi(st.BitsPerRaw); err == nil && b > 0 {
		return b
	}
	if strings.Contains(st.PixFmt, "10") || strings.Contains(strings.ToLower(st.Profile), "10") {
		return 10
	}
	if strings.Contains(st.PixFmt, "12") {
		return 12
	}
	return 8
}

func detectHDRFormat(st ffprobeStream) string {
	if st.CodecType != "video" {
		return "SDR"
	}
	for _, sd := range st.SideDataList {
		t := strings.ToLower(sd.SideDataType)
		if strings.Contains(t, "dovi") || strings.Contains(t, "dolby vision") {
			if sd.DVProfile == 7 {
				return "DV_P7"
			}
			return "DV_P8"
		}
		if strings.Contains(t, "hdr dynamic metadata") || strings.Contains(t, "hdr10+") {
			return "HDR10+"
		}
	}
	if strings.EqualFold(st.ColorTransfer, "smpte2084") || strings.EqualFold(st.ColorTransfer, "arib-std-b67") {
		return "HDR10"
	}
	return "SDR"
}

func detectChapterMarkers(chapters []ffprobeChapter) (introStart, introEnd, creditsStart int64) {
	for _, ch := range chapters {
		name := strings.ToLower(strings.TrimSpace(ch.Tags["title"]))
		if strings.Contains(name, "intro") || strings.Contains(name, "opening") {
			introStart = parseDurationMs(ch.StartTime)
			introEnd = parseDurationMs(ch.EndTime)
		}
		if strings.Contains(name, "credit") || strings.Contains(name, "outro") || strings.Contains(name, "ending") {
			creditsStart = parseDurationMs(ch.StartTime)
		}
	}
	return introStart, introEnd, creditsStart
}

type externalSubtitle struct {
	Path     string
	Codec    string
	Language string
	IsForced bool
}

func discoverExternalSubtitles(videoPath string) []externalSubtitle {
	dir := filepath.Dir(videoPath)
	base := strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var subs []externalSubtitle
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		ext := strings.ToLower(filepath.Ext(name))
		codec, ok := subtitleExtensions[ext]
		if !ok {
			continue
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		if stem != base && !strings.HasPrefix(stem, base+".") {
			continue
		}
		suffix := strings.TrimPrefix(stem, base)
		parts := strings.Split(strings.TrimPrefix(suffix, "."), ".")
		lang := "und"
		forced := false
		for _, p := range parts {
			low := strings.ToLower(strings.TrimSpace(p))
			switch low {
			case "":
			case "forced":
				forced = true
			case "de", "deu", "ger":
				lang = "ger"
			case "en", "eng":
				lang = "eng"
			case "fr", "fra", "fre":
				lang = "fra"
			case "es", "spa":
				lang = "spa"
			case "it", "ita":
				lang = "ita"
			default:
				if len(low) == 2 || len(low) == 3 {
					lang = low
				}
			}
		}
		subs = append(subs, externalSubtitle{
			Path:     filepath.Join(dir, name),
			Codec:    codec,
			Language: lang,
			IsForced: forced,
		})
	}
	return subs
}

func parseFilename(path string) (mediaType, title, seriesTitle string, season, episode, year int64) {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))

	// Pattern 1: "Dark S01E01 ..." or "Dark.S01E01"
	if m := episodePattern.FindStringSubmatch(base); len(m) == 4 {
		seriesTitle = cleanTitle(m[1])
		season, _ = strconv.ParseInt(m[2], 10, 64)
		episode, _ = strconv.ParseInt(m[3], 10, 64)
		return "episode", fmt.Sprintf("%s S%02dE%02d", seriesTitle, season, episode), seriesTitle, season, episode, 0
	}

	// Pattern 2: "Dark 1x01 ..."
	if m := altEpisodePattern.FindStringSubmatch(base); len(m) == 4 {
		seriesTitle = cleanTitle(m[1])
		season, _ = strconv.ParseInt(m[2], 10, 64)
		episode, _ = strconv.ParseInt(m[3], 10, 64)
		return "episode", fmt.Sprintf("%s S%02dE%02d", seriesTitle, season, episode), seriesTitle, season, episode, 0
	}

	// Pattern 3: Folder hierarchy "/series/Dark/Season 01/S01E01.mkv"
	if m := onlyEpisodePattern.FindStringSubmatch(base); len(m) == 3 {
		season, _ = strconv.ParseInt(m[1], 10, 64)
		episode, _ = strconv.ParseInt(m[2], 10, 64)
		parent := filepath.Base(filepath.Dir(path))
		if seasonDirPattern.MatchString(parent) {
			seriesTitle = cleanTitle(filepath.Base(filepath.Dir(filepath.Dir(path))))
		} else {
			seriesTitle = cleanTitle(parent)
		}
		if seriesTitle != "" {
			return "episode", fmt.Sprintf("%s S%02dE%02d", seriesTitle, season, episode), seriesTitle, season, episode, 0
		}
	}

	if ym := yearPattern.FindStringSubmatch(base); len(ym) >= 2 {
		yrStr := ym[1]
		if yrStr == "" && len(ym) >= 3 {
			yrStr = ym[2]
		}
		year, _ = strconv.ParseInt(yrStr, 10, 64)
		idx := strings.Index(base, yrStr)
		if idx > 0 {
			base = strings.TrimRight(base[:idx], " (._-")
		}
	}
	return "movie", cleanTitle(base), "", 0, 0, year
}

func cleanTitle(raw string) string {
	r := strings.NewReplacer(".", " ", "_", " ")
	return strings.TrimSpace(strings.Join(strings.Fields(r.Replace(raw)), " "))
}

func parseDurationMs(secStr string) int64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(secStr), 64)
	if err != nil || f < 0 {
		return 0
	}
	return int64(f * 1000)
}

func parseInt64(v string) int64 {
	i, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	return i
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
