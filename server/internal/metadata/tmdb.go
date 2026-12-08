package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/TheRudin/Kalenda/server/internal/db"
	"github.com/TheRudin/Kalenda/server/internal/db/sqlcgen"
)

const (
	tmdbAPIBase   = "https://api.themoviedb.org/3"
	tmdbImageBase = "https://image.tmdb.org/t/p/w780"
)

// Scraper fetches movie/series metadata from TMDB and caches images locally as WebP.
type Scraper struct {
	apiKey        string
	imageCacheDir string
	store         *db.Store
	client        *http.Client
	logger        *slog.Logger
}

// NewScraper creates a TMDB metadata scraper.
func NewScraper(apiKey, imageCacheDir string, store *db.Store, logger *slog.Logger) *Scraper {
	if logger == nil {
		logger = slog.Default()
	}
	_ = os.MkdirAll(imageCacheDir, 0o755)
	return &Scraper{
		apiKey:        strings.TrimSpace(apiKey),
		imageCacheDir: imageCacheDir,
		store:         store,
		client:        &http.Client{Timeout: 12 * time.Second},
		logger:        logger,
	}
}

// MatchResult represents enriched TMDB metadata for a media item.
type MatchResult struct {
	TMDBID       int64  `json:"tmdb_id"`
	Title        string `json:"title"`
	Overview     string `json:"overview"`
	Year         int64  `json:"year"`
	FSKRating    int64  `json:"fsk_rating"`
	PosterPath   string `json:"poster_path"`
	BackdropPath string `json:"backdrop_path"`
}

// RematchItem fetches metadata by TMDB ID (or search query) and updates SQLite + local WebP cache.
func (s *Scraper) RematchItem(ctx context.Context, mediaID string, tmdbID int64, query string) (sqlcgen.MediaItem, error) {
	item, err := s.store.ReadQueries().GetMediaItemByID(ctx, mediaID)
	if err != nil {
		return sqlcgen.MediaItem{}, err
	}

	var matched MatchResult
	if s.apiKey != "" {
		if tmdbID > 0 {
			m, err := s.fetchByID(ctx, item.Type, tmdbID)
			if err != nil {
				return sqlcgen.MediaItem{}, err
			}
			matched = m
		} else {
			searchTerm := strings.TrimSpace(query)
			if searchTerm == "" {
				searchTerm = item.Title
			}
			m, err := s.searchFirst(ctx, item.Type, searchTerm)
			if err != nil {
				return sqlcgen.MediaItem{}, err
			}
			matched = m
		}
	} else {
		// Graceful offline/no-API-key rematch: preserve user-supplied title/tmdb_id cleanly.
		matched = MatchResult{
			TMDBID:       tmdbID,
			Title:        firstNonEmpty(query, item.Title),
			Overview:     item.Overview,
			Year:         item.Year,
			FSKRating:    item.FskRating,
			PosterPath:   item.PosterPath,
			BackdropPath: item.BackdropPath,
		}
	}

	if matched.PosterPath != "" && strings.HasPrefix(matched.PosterPath, "/") {
		if cached, err := s.cacheImageAsWebP(ctx, matched.PosterPath, fmt.Sprintf("poster_%s_%d.webp", item.ID, matched.TMDBID)); err == nil {
			matched.PosterPath = "/api/v1/library/images/" + cached
		}
	}
	if matched.BackdropPath != "" && strings.HasPrefix(matched.BackdropPath, "/") {
		if cached, err := s.cacheImageAsWebP(ctx, matched.BackdropPath, fmt.Sprintf("backdrop_%s_%d.webp", item.ID, matched.TMDBID)); err == nil {
			matched.BackdropPath = "/api/v1/library/images/" + cached
		}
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
			PosterPath:   matched.PosterPath,
			BackdropPath: matched.BackdropPath,
			ID:           item.ID,
		})
		return uErr
	})
	return updated, err
}

// EnrichAsync triggers background TMDB matching when an API key is configured.
func (s *Scraper) EnrichAsync(mediaID string) {
	if s.apiKey == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := s.RematchItem(ctx, mediaID, 0, ""); err != nil {
			s.logger.Debug("tmdb auto-enrich skipped", "media_id", mediaID, "err", err)
		}
	}()
}

// ImageCacheDir returns the directory storing cached WebP images.
func (s *Scraper) ImageCacheDir() string {
	return s.imageCacheDir
}

func (s *Scraper) searchFirst(ctx context.Context, mediaType, query string) (MatchResult, error) {
	endpoint := "movie"
	if mediaType == "episode" {
		endpoint = "tv"
	}
	u := fmt.Sprintf("%s/search/%s?api_key=%s&language=de-DE&query=%s",
		tmdbAPIBase, endpoint, url.QueryEscape(s.apiKey), url.QueryEscape(query))

	var payload struct {
		Results []struct {
			ID           int64  `json:"id"`
			Title        string `json:"title"`
			Name         string `json:"name"`
			Overview     string `json:"overview"`
			ReleaseDate  string `json:"release_date"`
			FirstAirDate string `json:"first_air_date"`
			PosterPath   string `json:"poster_path"`
			BackdropPath string `json:"backdrop_path"`
		} `json:"results"`
	}
	if err := s.getJSON(ctx, u, &payload); err != nil {
		return MatchResult{}, err
	}
	if len(payload.Results) == 0 {
		return MatchResult{}, fmt.Errorf("no TMDB match found for %q", query)
	}
	r := payload.Results[0]
	return s.fetchByID(ctx, mediaType, r.ID)
}

func (s *Scraper) fetchByID(ctx context.Context, mediaType string, tmdbID int64) (MatchResult, error) {
	endpoint := "movie"
	appendExtra := "release_dates"
	if mediaType == "episode" {
		endpoint = "tv"
		appendExtra = "content_ratings"
	}
	u := fmt.Sprintf("%s/%s/%d?api_key=%s&language=de-DE&append_to_response=%s",
		tmdbAPIBase, endpoint, tmdbID, url.QueryEscape(s.apiKey), appendExtra)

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

	return MatchResult{
		TMDBID:       resp.ID,
		Title:        firstNonEmpty(resp.Title, resp.Name),
		Overview:     resp.Overview,
		Year:         year,
		FSKRating:    fsk,
		PosterPath:   resp.PosterPath,
		BackdropPath: resp.BackdropPath,
	}, nil
}

func (s *Scraper) cacheImageAsWebP(ctx context.Context, tmdbPath, outName string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tmdbImageBase+tmdbPath, nil)
	if err != nil {
		return "", err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("tmdb image status %d", resp.StatusCode)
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
	cmd := exec.CommandContext(ctx, "ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-i", tmpRaw, "-c:v", "libwebp", "-quality", "82", destPath)
	if err := cmd.Run(); err != nil {
		// Fallback to keeping original bytes if libwebp encoder is absent.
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
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("tmdb request failed: HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func parseFSK(raw string) int64 {
	clean := strings.TrimSpace(strings.TrimPrefix(strings.ToUpper(raw), "FSK"))
	clean = strings.TrimSpace(strings.TrimPrefix(clean, "-"))
	if clean == "" {
		return -1
	}
	v, err := strconv.ParseInt(clean, 10, 64)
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
