package metadata

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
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
)

const (
	tmdbAPIBase      = "https://api.themoviedb.org/3"
	tmdbPosterBase   = "https://image.tmdb.org/t/p/w500"
	tmdbBackdropBase = "https://image.tmdb.org/t/p/w1280"
	SettingTMDBKey   = "tmdb_api_key"
)

var (
	htmlTagPattern    = regexp.MustCompile(`<[^>]*>`)
	episodeStripRegex = regexp.MustCompile(`(?i)\s+S\d{1,2}E\d{1,3}.*$`)
)

// Scraper fetches movie/series metadata from TMDB (primary when API key is configured)
// with automatic zero-config fallbacks (iTunes DE for movies, TVMaze for series),
// caches all cover artwork locally as WebP, and stores everything permanently in SQLite.
type Scraper struct {
	mu            sync.RWMutex
	apiKey        string
	imageCacheDir string
	store         *db.Store
	client        *http.Client
	logger        *slog.Logger
	enriching     atomic.Bool
}

// NewScraper creates a metadata scraper and restores any saved TMDB API key from SQLite.
func NewScraper(envAPIKey, imageCacheDir string, store *db.Store, logger *slog.Logger) *Scraper {
	if logger == nil {
		logger = slog.Default()
	}
	_ = os.MkdirAll(imageCacheDir, 0o755)

	key := strings.TrimSpace(envAPIKey)
	if key == "" && store != nil {
		if saved, err := store.ReadQueries().GetSetting(context.Background(), SettingTMDBKey); err == nil && strings.TrimSpace(saved) != "" {
			key = strings.TrimSpace(saved)
		}
	}

	return &Scraper{
		apiKey:        key,
		imageCacheDir: imageCacheDir,
		store:         store,
		client:        newHTTPClient(),
		logger:        logger,
	}
}

func newHTTPClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if certFile := strings.TrimSpace(os.Getenv("SSL_CERT_FILE")); certFile != "" {
		if pemData, err := os.ReadFile(certFile); err == nil {
			pool, err := x509.SystemCertPool()
			if err != nil || pool == nil {
				pool = x509.NewCertPool()
			}
			if pool.AppendCertsFromPEM(pemData) {
				tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
			}
		}
	}
	return &http.Client{Timeout: 12 * time.Second, Transport: tr}
}

// SetAPIKey updates the active TMDB API key in memory and persists it in SQLite.
func (s *Scraper) SetAPIKey(ctx context.Context, key string) error {
	clean := strings.TrimSpace(key)
	s.mu.Lock()
	s.apiKey = clean
	s.mu.Unlock()
	if s.store == nil {
		return nil
	}
	return s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
		return q.UpsertSetting(ctx, sqlcgen.UpsertSettingParams{
			Key:   SettingTMDBKey,
			Value: clean,
		})
	})
}

// HasAPIKey returns whether a TMDB API key is configured.
func (s *Scraper) HasAPIKey() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.apiKey != ""
}

func (s *Scraper) currentKey() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.apiKey
}

// MatchResult represents enriched metadata for a media item (and optional parent series).
type MatchResult struct {
	TMDBID         int64  `json:"tmdb_id"`
	Title          string `json:"title"`
	Overview       string `json:"overview"`
	SeriesTitle    string `json:"series_title,omitempty"`
	SeriesOverview string `json:"series_overview,omitempty"`
	Year           int64  `json:"year"`
	FSKRating      int64  `json:"fsk_rating"`
	PosterURL      string `json:"poster_url"`
	BackdropURL    string `json:"backdrop_url"`
	PosterPath     string `json:"poster_path"`
	BackdropPath   string `json:"backdrop_path"`
}

// RematchItem fetches metadata by TMDB ID or search query (TMDB primary, automatic iTunes/TVMaze fallback)
// and persists title, overview, year, FSK, and locally cached WebP cover/backdrop in SQLite.
func (s *Scraper) RematchItem(ctx context.Context, mediaID string, tmdbID int64, query string) (sqlcgen.MediaItem, error) {
	item, err := s.store.ReadQueries().GetMediaItemByID(ctx, mediaID)
	if err != nil {
		return sqlcgen.MediaItem{}, err
	}

	searchTitle := strings.TrimSpace(query)
	if searchTitle == "" {
		searchTitle = s.resolveSearchTitle(ctx, item)
	}

	apiKey := s.currentKey()
	var matched MatchResult
	var fetchErr error

	if apiKey != "" {
		if tmdbID > 0 {
			matched, fetchErr = s.fetchTMDBByID(ctx, apiKey, item, tmdbID)
		} else {
			matched, fetchErr = s.searchTMDB(ctx, apiKey, item, searchTitle)
		}
		if fetchErr != nil {
			s.logger.Warn("tmdb lookup failed, trying automatic fallback", "title", searchTitle, "err", fetchErr)
		}
	}

	// Automatic zero-config fallback when no TMDB key is configured or TMDB lookup failed
	if matched.PosterURL == "" && matched.Overview == "" {
		if item.Type == "episode" {
			if fb, err := s.searchTVMaze(ctx, searchTitle, item.SeasonNumber, item.EpisodeNumber); err == nil {
				matched = fb
			}
		} else {
			if fb, err := s.searchIMDbAndWikiDE(ctx, searchTitle, item.Year); err == nil {
				matched = fb
			}
		}
	}

	// If still nothing found online, preserve existing or user-supplied values cleanly
	if matched.Title == "" {
		matched.Title = firstNonEmpty(query, item.Title)
	}
	if matched.Overview == "" {
		matched.Overview = item.Overview
	}
	if matched.Year == 0 {
		matched.Year = item.Year
	}
	if matched.TMDBID == 0 {
		matched.TMDBID = firstNonZero(tmdbID, item.TmdbID)
	}
	if matched.FSKRating == 0 {
		matched.FSKRating = item.FskRating
	}

	// Cache poster & backdrop locally as WebP so Web-UI & Fire TV load instantaneously from SQLite/disk
	posterPath := item.PosterPath
	if matched.PosterURL != "" {
		if cached, err := s.cacheImageAsWebP(ctx, matched.PosterURL, fmt.Sprintf("poster_%s.webp", item.ID)); err == nil {
			posterPath = "/api/v1/library/images/" + cached
		} else {
			s.logger.Warn("poster cache failed", "media_id", item.ID, "url", matched.PosterURL, "err", err)
		}
	}

	backdropPath := item.BackdropPath
	if matched.BackdropURL != "" {
		if cached, err := s.cacheImageAsWebP(ctx, matched.BackdropURL, fmt.Sprintf("backdrop_%s.webp", item.ID)); err == nil {
			backdropPath = "/api/v1/library/images/" + cached
		} else {
			s.logger.Warn("backdrop cache failed", "media_id", item.ID, "url", matched.BackdropURL, "err", err)
		}
	} else if backdropPath == "" && posterPath != "" {
		// Use cached poster as backdrop fallback so hero banners always have rich artwork
		backdropPath = posterPath
	}

	var updated sqlcgen.MediaItem
	err = s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
		var uErr error
		updated, uErr = q.UpdateMediaMetadata(ctx, sqlcgen.UpdateMediaMetadataParams{
			Title:        firstNonEmpty(matched.Title, item.Title),
			Overview:     matched.Overview,
			Year:         matched.Year,
			TmdbID:       matched.TMDBID,
			FskRating:    matched.FSKRating,
			PosterPath:   posterPath,
			BackdropPath: backdropPath,
			ID:           item.ID,
		})
		if uErr != nil {
			return uErr
		}
		// Keep parent series table enriched with the series-level poster, backdrop, overview & year
		if item.Type == "episode" && item.SeriesID.Valid {
			if existingSeries, sErr := q.GetSeriesByID(ctx, item.SeriesID.String); sErr == nil {
				_, _ = q.UpdateSeriesMetadata(ctx, sqlcgen.UpdateSeriesMetadataParams{
					Title:        firstNonEmpty(matched.SeriesTitle, existingSeries.Title),
					Overview:     firstNonEmpty(matched.SeriesOverview, existingSeries.Overview, matched.Overview),
					Year:         firstNonZero(matched.Year, existingSeries.Year),
					TmdbID:       firstNonZero(matched.TMDBID, existingSeries.TmdbID),
					FskRating:    firstNonZero(matched.FSKRating, existingSeries.FskRating),
					PosterPath:   firstNonEmpty(posterPath, existingSeries.PosterPath),
					BackdropPath: firstNonEmpty(backdropPath, existingSeries.BackdropPath),
					ID:           existingSeries.ID,
				})
			}
		}
		return nil
	})
	return updated, err
}

// EnrichItem synchronously enriches a single media item (used by bounded scanner workers).
func (s *Scraper) EnrichItem(ctx context.Context, mediaID string) error {
	_, err := s.RematchItem(ctx, mediaID, 0, "")
	return err
}

// EnrichAsync triggers enrichment for a single item (bounded by caller).
func (s *Scraper) EnrichAsync(mediaID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := s.EnrichItem(ctx, mediaID); err != nil {
		s.logger.Debug("auto metadata enrichment skipped", "media_id", mediaID, "err", err)
	}
}

// EnrichMissing enriches all items in SQLite that are currently missing a poster or overview.
// Protected by a single-flight guard and panic recovery so overlapping scans never crash or thrash.
func (s *Scraper) EnrichMissing(ctx context.Context) (enriched int, failed int) {
	if s == nil || s.store == nil || !s.enriching.CompareAndSwap(false, true) {
		return 0, 0
	}
	defer func() {
		if r := recover(); r != nil {
			s.logger.Error("recovered panic in metadata enrichment", "panic", r)
		}
		s.enriching.Store(false)
	}()

	items, err := s.store.ReadQueries().ListItemsMissingMetadata(ctx)
	if err != nil {
		return 0, 1
	}
	for _, it := range items {
		if ctx.Err() != nil {
			break
		}
		if _, err := s.RematchItem(ctx, it.ID, it.TmdbID, ""); err != nil {
			failed++
		} else {
			enriched++
		}
	}
	return enriched, failed
}

// ImageCacheDir returns the directory storing cached WebP images.
func (s *Scraper) ImageCacheDir() string {
	return s.imageCacheDir
}

func (s *Scraper) resolveSearchTitle(ctx context.Context, item sqlcgen.MediaItem) string {
	if item.Type == "episode" {
		if item.SeriesID.Valid {
			if ser, err := s.store.ReadQueries().GetSeriesByID(ctx, item.SeriesID.String); err == nil && ser.Title != "" {
				return ser.Title
			}
		}
		return strings.TrimSpace(episodeStripRegex.ReplaceAllString(item.Title, ""))
	}
	return item.Title
}

// --- TMDB (Primary when API key is configured) ---

func (s *Scraper) searchTMDB(ctx context.Context, apiKey string, item sqlcgen.MediaItem, query string) (MatchResult, error) {
	endpoint := "movie"
	if item.Type == "episode" {
		endpoint = "tv"
	}
	u := fmt.Sprintf("%s/search/%s?api_key=%s&language=de-DE&query=%s",
		tmdbAPIBase, endpoint, url.QueryEscape(apiKey), url.QueryEscape(query))
	if item.Type == "movie" && item.Year > 0 {
		u += fmt.Sprintf("&year=%d", item.Year)
	}

	var payload struct {
		Results []struct {
			ID int64 `json:"id"`
		} `json:"results"`
	}
	if err := s.getJSON(ctx, u, &payload); err != nil {
		return MatchResult{}, err
	}
	if len(payload.Results) == 0 {
		return MatchResult{}, fmt.Errorf("no TMDB match found for %q", query)
	}
	return s.fetchTMDBByID(ctx, apiKey, item, payload.Results[0].ID)
}

func (s *Scraper) fetchTMDBByID(ctx context.Context, apiKey string, item sqlcgen.MediaItem, tmdbID int64) (MatchResult, error) {
	endpoint := "movie"
	appendExtra := "release_dates"
	if item.Type == "episode" {
		endpoint = "tv"
		appendExtra = "content_ratings"
	}
	u := fmt.Sprintf("%s/%s/%d?api_key=%s&language=de-DE&append_to_response=%s",
		tmdbAPIBase, endpoint, tmdbID, url.QueryEscape(apiKey), appendExtra)

	var resp struct {
		ID           int64  `json:"id"`
		Title        string `json:"title"`
		Name         string `json:"name"`
		Overview     string `json:"overview"`
		ReleaseDate  string `json:"release_date"`
		FirstAirDate string `json:"first_air_date"`
		PosterPath   string `json:"poster_path"`
		BackdropPath string `json:"backdrop_path"`
		ReleaseDates struct {
			Results []struct {
				ISO31661     string `json:"iso_3166_1"`
				ReleaseDates []struct {
					Certification string `json:"certification"`
				} `json:"release_dates"`
			} `json:"results"`
		} `json:"release_dates"`
		ContentRatings struct {
			Results []struct {
				ISO31661 string `json:"iso_3166_1"`
				Rating   string `json:"rating"`
			} `json:"results"`
		} `json:"content_ratings"`
	}
	if err := s.getJSON(ctx, u, &resp); err != nil {
		return MatchResult{}, err
	}

	fsk := int64(12)
	for _, r := range resp.ReleaseDates.Results {
		if r.ISO31661 == "DE" {
			for _, rd := range r.ReleaseDates {
				if parsed := parseFSK(rd.Certification); parsed >= 0 {
					fsk = parsed
					break
				}
			}
		}
	}
	for _, r := range resp.ContentRatings.Results {
		if r.ISO31661 == "DE" {
			if parsed := parseFSK(r.Rating); parsed >= 0 {
				fsk = parsed
				break
			}
		}
	}

	dateStr := firstNonEmpty(resp.ReleaseDate, resp.FirstAirDate)
	year := int64(0)
	if len(dateStr) >= 4 {
		if y, err := strconv.ParseInt(dateStr[:4], 10, 64); err == nil {
			year = y
		}
	}

	title := firstNonEmpty(resp.Title, resp.Name)
	overview := resp.Overview
	if item.Type == "episode" && item.SeasonNumber > 0 && item.EpisodeNumber > 0 {
		title = fmt.Sprintf("%s · S%02dE%02d", title, item.SeasonNumber, item.EpisodeNumber)
		epURL := fmt.Sprintf("%s/tv/%d/season/%d/episode/%d?api_key=%s&language=de-DE",
			tmdbAPIBase, tmdbID, item.SeasonNumber, item.EpisodeNumber, url.QueryEscape(apiKey))
		var ep struct {
			Name     string `json:"name"`
			Overview string `json:"overview"`
		}
		if err := s.getJSON(ctx, epURL, &ep); err == nil {
			if ep.Name != "" {
				title = fmt.Sprintf("%s · S%02dE%02d – %s", firstNonEmpty(resp.Title, resp.Name), item.SeasonNumber, item.EpisodeNumber, ep.Name)
			}
			if ep.Overview != "" {
				overview = ep.Overview
			}
		}
	}

	var posterURL, backdropURL string
	if resp.PosterPath != "" {
		posterURL = tmdbPosterBase + resp.PosterPath
	}
	if resp.BackdropPath != "" {
		backdropURL = tmdbBackdropBase + resp.BackdropPath
	}

	return MatchResult{
		TMDBID:         resp.ID,
		Title:          title,
		Overview:       overview,
		SeriesTitle:    firstNonEmpty(resp.Name, resp.Title),
		SeriesOverview: resp.Overview,
		Year:           year,
		FSKRating:      fsk,
		PosterURL:      posterURL,
		BackdropURL:    backdropURL,
	}, nil
}

// --- Zero-Config Automatic Fallbacks (IMDb Poster + Wikipedia DE Summary for Movies, TVMaze for Series) ---

func (s *Scraper) searchIMDbAndWikiDE(ctx context.Context, title string, year int64) (MatchResult, error) {
	clean := strings.TrimSpace(title)
	if clean == "" {
		return MatchResult{}, fmt.Errorf("empty movie title")
	}
	first := "a"
	for _, r := range strings.ToLower(clean) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			first = string(r)
			break
		}
	}
	u := fmt.Sprintf("https://v3.sg.media-imdb.com/suggestion/%s/%s.json", first, url.PathEscape(strings.ToLower(clean)))
	var payload struct {
		D []struct {
			ID   string `json:"id"`
			L    string `json:"l"`
			QID  string `json:"qid"`
			S    string `json:"s"`
			Year int64  `json:"y"`
			I    struct {
				ImageURL string `json:"imageUrl"`
			} `json:"i"`
		} `json:"d"`
	}
	if err := s.getJSON(ctx, u, &payload); err != nil {
		return MatchResult{}, err
	}
	if len(payload.D) == 0 {
		return MatchResult{}, fmt.Errorf("no IMDb match for %q", title)
	}

	best := payload.D[0]
	foundBest := false
	// Prefer exact movie match with matching release year
	for _, cand := range payload.D {
		if cand.I.ImageURL == "" {
			continue
		}
		isMovie := cand.QID == "movie" || cand.QID == "tvMovie"
		if isMovie && year > 0 && cand.Year == year {
			best = cand
			foundBest = true
			break
		}
	}
	if !foundBest {
		for _, cand := range payload.D {
			if cand.I.ImageURL != "" && (cand.QID == "movie" || cand.QID == "tvMovie") {
				best = cand
				foundBest = true
				break
			}
		}
	}
	if !foundBest {
		for _, cand := range payload.D {
			if cand.I.ImageURL != "" {
				best = cand
				break
			}
		}
	}

	resolvedTitle := firstNonEmpty(best.L, clean)
	resolvedYear := firstNonZero(best.Year, year)

	// Fetch clean German summary from Wikipedia DE (falls back to cast summary if unavailable)
	overview := s.fetchWikiDESummary(ctx, resolvedTitle)
	if overview == "" && best.S != "" {
		overview = "Mit " + best.S
	}

	return MatchResult{
		Title:       resolvedTitle,
		Overview:    overview,
		Year:        resolvedYear,
		FSKRating:   12,
		PosterURL:   best.I.ImageURL,
		BackdropURL: best.I.ImageURL,
	}, nil
}

func (s *Scraper) fetchWikiDESummary(ctx context.Context, title string) string {
	for _, candidate := range []string{title + " (Film)", title} {
		u := fmt.Sprintf("https://de.wikipedia.org/api/rest_v1/page/summary/%s", url.PathEscape(strings.ReplaceAll(candidate, " ", "_")))
		var resp struct {
			Type    string `json:"type"`
			Extract string `json:"extract"`
		}
		if err := s.getJSON(ctx, u, &resp); err == nil && resp.Type == "standard" && strings.TrimSpace(resp.Extract) != "" {
			return strings.TrimSpace(resp.Extract)
		}
	}
	return ""
}

func (s *Scraper) searchTVMaze(ctx context.Context, seriesTitle string, season, episode int64) (MatchResult, error) {
	u := fmt.Sprintf("https://api.tvmaze.com/singlesearch/shows?q=%s", url.QueryEscape(seriesTitle))
	var show struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		Summary   string `json:"summary"`
		Premiered string `json:"premiered"`
		Image     struct {
			Medium   string `json:"medium"`
			Original string `json:"original"`
		} `json:"image"`
	}
	if err := s.getJSON(ctx, u, &show); err != nil {
		return MatchResult{}, err
	}
	if show.ID == 0 {
		return MatchResult{}, fmt.Errorf("no TVMaze show match for %q", seriesTitle)
	}

	year := int64(0)
	if len(show.Premiered) >= 4 {
		if y, err := strconv.ParseInt(show.Premiered[:4], 10, 64); err == nil {
			year = y
		}
	}

	title := show.Name
	overview := stripHTML(show.Summary)
	posterURL := firstNonEmpty(show.Image.Original, show.Image.Medium)
	backdropURL := posterURL

	if season > 0 && episode > 0 {
		title = fmt.Sprintf("%s · S%02dE%02d", show.Name, season, episode)
		epURL := fmt.Sprintf("https://api.tvmaze.com/shows/%d/episodebynumber?season=%d&number=%d", show.ID, season, episode)
		var ep struct {
			Name    string `json:"name"`
			Summary string `json:"summary"`
			Image   struct {
				Original string `json:"original"`
			} `json:"image"`
		}
		if err := s.getJSON(ctx, epURL, &ep); err == nil {
			if ep.Name != "" {
				title = fmt.Sprintf("%s · S%02dE%02d – %s", show.Name, season, episode, ep.Name)
			}
			if cleaned := stripHTML(ep.Summary); cleaned != "" {
				overview = cleaned
			}
			if ep.Image.Original != "" {
				backdropURL = ep.Image.Original
			}
		}
	}

	return MatchResult{
		Title:          title,
		Overview:       overview,
		SeriesTitle:    show.Name,
		SeriesOverview: stripHTML(show.Summary),
		Year:           year,
		FSKRating:      12,
		PosterURL:      posterURL,
		BackdropURL:    backdropURL,
	}, nil
}

func (s *Scraper) cacheImageAsWebP(ctx context.Context, imageURL, outName string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "KalendaMediaServer/1.0")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("image download status %d", resp.StatusCode)
	}

	if err := os.MkdirAll(s.imageCacheDir, 0o755); err != nil {
		return "", err
	}
	tmpRaw := filepath.Join(s.imageCacheDir, outName+".orig")
	f, err := os.Create(tmpRaw)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpRaw)
		return "", err
	}
	_ = f.Close()
	defer os.Remove(tmpRaw)

	destPath := filepath.Join(s.imageCacheDir, outName)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-i", tmpRaw, "-c:v", "libwebp", "-quality", "84", destPath)
	if err := cmd.Run(); err != nil {
		fallbackName := strings.TrimSuffix(outName, ".webp") + ".jpg"
		fallbackPath := filepath.Join(s.imageCacheDir, fallbackName)
		if renameErr := os.Rename(tmpRaw, fallbackPath); renameErr != nil {
			return "", err
		}
		return fallbackName, nil
	}
	return outName, nil
}

func (s *Scraper) getJSON(ctx context.Context, u string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "KalendaMediaServer/1.0")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("metadata request failed: HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func stripHTML(in string) string {
	return strings.TrimSpace(htmlTagPattern.ReplaceAllString(in, ""))
}

func parseFSK(raw string) int64 {
	upper := strings.ToUpper(strings.TrimSpace(raw))
	if upper == "" {
		return -1
	}
	for _, prefix := range []string{"FSK", "AB", "DE:", "-"} {
		upper = strings.TrimSpace(strings.TrimPrefix(upper, prefix))
	}
	fields := strings.Fields(upper)
	if len(fields) == 0 {
		return -1
	}
	v, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return -1
	}
	return v
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstNonZero(values ...int64) int64 {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}
