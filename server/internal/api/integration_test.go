package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/TheRudin/Kalenda/server/internal/api"
	"github.com/TheRudin/Kalenda/server/internal/auth"
	"github.com/TheRudin/Kalenda/server/internal/config"
	"github.com/TheRudin/Kalenda/server/internal/db"
	"github.com/TheRudin/Kalenda/server/internal/db/sqlcgen"
	"github.com/TheRudin/Kalenda/server/internal/decision"
	"github.com/TheRudin/Kalenda/server/internal/metadata"
	"github.com/TheRudin/Kalenda/server/internal/scanner"
	"github.com/TheRudin/Kalenda/server/internal/transcode"
	"github.com/TheRudin/Kalenda/server/internal/webhook"
	"github.com/google/uuid"
)

type testEnv struct {
	srv     *api.Server
	store   *db.Store
	scanner *scanner.Scanner
	trans   *transcode.Manager
	ts      *httptest.Server
	mediaDir string
	shmDir   string
	token    string
	refresh  string
	profileID string
	userID   string
}

func setupTestEnv(t *testing.T) *testEnv {
	t.Helper()
	tmp := t.TempDir()
	mediaDir := filepath.Join(tmp, "media")
	shmDir := filepath.Join(tmp, "shm")
	imgDir := filepath.Join(tmp, "images")
	backupDir := filepath.Join(tmp, "backups")
	_ = os.MkdirAll(mediaDir, 0o755)
	_ = os.MkdirAll(shmDir, 0o755)

	cfg := config.Config{
		DBPath:          filepath.Join(tmp, "kalenda_test.db"),
		MediaDirs:       []string{mediaDir},
		ImageCacheDir:   imgDir,
		TranscodeDir:    shmDir,
		BackupDir:       backupDir,
		JWTSecret:       "integration-test-secret",
		HWAccel:         "software",
		AdminUser:       "admin",
		AdminPass:       "kalenda-test-pass",
		ScanWorkers:     2,
		EnableTrickplay: false,
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	store, err := db.Open(context.Background(), cfg.DBPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	authSvc := auth.NewService(cfg.JWTSecret)
	scraper := metadata.NewScraper("", cfg.ImageCacheDir, store, logger)
	scan := scanner.New(store, scraper, cfg.MediaDirs, cfg.ImageCacheDir, 2, false, logger)
	trans := transcode.NewManager(shmDir, transcode.HWAccelSoftware, "", 30*time.Second, logger)
	t.Cleanup(func() { trans.Close() })

	srv := api.NewServer(cfg, store, authSvc, scan, scraper, trans, webhook.NewDispatcher(store, logger), logger)
	if err := srv.SeedAdmin(context.Background()); err != nil {
		t.Fatalf("SeedAdmin: %v", err)
	}

	ts := httptest.NewServer(srv.Router)
	t.Cleanup(ts.Close)

	// Login to get JWT + default profile
	loginBody, _ := json.Marshal(map[string]string{
		"username": cfg.AdminUser,
		"password": cfg.AdminPass,
	})
	resp, err := http.Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatalf("login request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status: %d", resp.StatusCode)
	}
	var loginData struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		User         struct {
			ID string `json:"id"`
		} `json:"user"`
		Profiles []struct {
			ID string `json:"id"`
		} `json:"profiles"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&loginData); err != nil {
		t.Fatalf("decode login: %v", err)
	}

	return &testEnv{
		srv:       srv,
		store:     store,
		scanner:   scan,
		trans:     trans,
		ts:        ts,
		mediaDir:  mediaDir,
		shmDir:    shmDir,
		token:     loginData.AccessToken,
		refresh:   loginData.RefreshToken,
		profileID: loginData.Profiles[0].ID,
		userID:    loginData.User.ID,
	}
}

func generateSyntheticMKV(t *testing.T, destPath string) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed in PATH")
	}
	cmd := exec.Command("ffmpeg",
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24:duration=4",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=4",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "ultrafast",
		"-c:a", "aac", "-b:a", "96k",
		"-metadata:s:a:0", "language=ger",
		destPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg synthetic mkv failed: %v\n%s", err, string(out))
	}
}

func TestIntegrationScannerDirectPlayRangeAndHLS(t *testing.T) {
	env := setupTestEnv(t)

	mkvPath := filepath.Join(env.mediaDir, "Kalenda.Demo.(2026).mkv")
	srtPath := filepath.Join(env.mediaDir, "Kalenda.Demo.(2026).de.srt")
	generateSyntheticMKV(t, mkvPath)
	if err := os.WriteFile(srtPath, []byte("1\n00:00:00,000 --> 00:00:02,000\nHallo Kalenda\n"), 0o644); err != nil {
		t.Fatalf("write srt: %v", err)
	}

	// 1. Scanner & Probing + External SRT + Idempotency
	stats1, err := env.scanner.ScanAll(context.Background())
	if err != nil {
		t.Fatalf("ScanAll #1 failed: %v", err)
	}
	if stats1.Scanned != 1 || stats1.Subtitles != 1 {
		t.Fatalf("expected 1 scanned item and 1 external subtitle, got %+v", stats1)
	}

	stats2, err := env.scanner.ScanAll(context.Background())
	if err != nil {
		t.Fatalf("ScanAll #2 failed: %v", err)
	}
	if stats2.Scanned != 0 || stats2.Skipped != 1 {
		t.Fatalf("expected idempotent re-scan (0 scanned, 1 skipped), got %+v", stats2)
	}

	// Fetch library item via API
	req, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/api/v1/library/items?profile_id="+env.profileID, nil)
	req.Header.Set("Authorization", "Bearer "+env.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("list items: %v", err)
	}
	defer resp.Body.Close()
	var listResp struct {
		Items []struct {
			ID      string `json:"id"`
			Title   string `json:"title"`
			Streams []struct {
				StreamType   string `json:"stream_type"`
				Codec        string `json:"codec"`
				Language     string `json:"language"`
				ExternalPath string `json:"external_path"`
			} `json:"streams"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listResp); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listResp.Items) != 1 {
		t.Fatalf("expected 1 library item, got %d", len(listResp.Items))
	}
	mediaID := listResp.Items[0].ID
	if len(listResp.Items[0].Streams) < 3 {
		t.Fatalf("expected video + audio + external srt streams, got %+v", listResp.Items[0].Streams)
	}

	// 2. Direct Play HTTP 206 Partial Content Range & Auth 401
	unauthResp, err := http.Get(env.ts.URL + "/stream/direct/" + mediaID)
	if err != nil {
		t.Fatalf("unauth direct stream: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without JWT, got %d", unauthResp.StatusCode)
	}

	rangeReq, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/stream/direct/"+mediaID, nil)
	rangeReq.Header.Set("Authorization", "Bearer "+env.token)
	rangeReq.Header.Set("Range", "bytes=0-1023")
	rangeResp, err := http.DefaultClient.Do(rangeReq)
	if err != nil {
		t.Fatalf("range request: %v", err)
	}
	defer rangeResp.Body.Close()
	if rangeResp.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected HTTP 206 Partial Content, got %d", rangeResp.StatusCode)
	}
	if rangeResp.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("expected Accept-Ranges: bytes, got %q", rangeResp.Header.Get("Accept-Ranges"))
	}
	if rangeResp.Header.Get("Content-Range") == "" {
		t.Fatalf("expected Content-Range header")
	}
	bodyBytes, _ := io.ReadAll(rangeResp.Body)
	if len(bodyBytes) != 1024 {
		t.Fatalf("expected exactly 1024 bytes, got %d", len(bodyBytes))
	}

	// 3. HLS Session Lifecycle & /dev/shm Cleanup
	negPayload, _ := json.Marshal(map[string]any{
		"media_id":      mediaID,
		"profile_id":    env.profileID,
		"start_seconds": 0,
		"capabilities": decision.ClientCapabilities{
			Platform:            "web",
			SupportedContainers: []string{"fmp4"},
			SupportedVideo:      []string{"h264"},
			SupportedAudio:      []string{"aac"},
			SupportedHDR:        []string{"SDR"},
			Supports10Bit:       false,
			MaxBitrateBps:       500_000, // Force software libx264 transcode
		},
	})
	negReq, _ := http.NewRequest(http.MethodPost, env.ts.URL+"/api/v1/playback/negotiate", bytes.NewReader(negPayload))
	negReq.Header.Set("Authorization", "Bearer "+env.token)
	negReq.Header.Set("Content-Type", "application/json")
	negResp, err := http.DefaultClient.Do(negReq)
	if err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	defer negResp.Body.Close()
	if negResp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(negResp.Body)
		t.Fatalf("negotiate status %d: %s", negResp.StatusCode, string(raw))
	}
	var negData struct {
		SessionID string `json:"session_id"`
		StreamURL string `json:"stream_url"`
	}
	if err := json.NewDecoder(negResp.Body).Decode(&negData); err != nil {
		t.Fatalf("decode negotiate: %v", err)
	}

	workDir, ok := env.trans.WorkDir(negData.SessionID)
	if !ok {
		t.Fatalf("expected active transcode workDir for session %s", negData.SessionID)
	}

	// Fetch master.m3u8, init.mp4, seg_0000.m4s
	for _, artifact := range []string{"master.m3u8", "init.mp4", "seg_0000.m4s"} {
		artReq, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/stream/hls/%s/%s", env.ts.URL, negData.SessionID, artifact), nil)
		artReq.Header.Set("Authorization", "Bearer "+env.token)
		artResp, err := http.DefaultClient.Do(artReq)
		if err != nil {
			t.Fatalf("fetch %s: %v", artifact, err)
		}
		artBytes, _ := io.ReadAll(artResp.Body)
		_ = artResp.Body.Close()
		if artResp.StatusCode != http.StatusOK || len(artBytes) == 0 {
			t.Fatalf("expected non-empty 200 for %s, got %d (%d bytes)", artifact, artResp.StatusCode, len(artBytes))
		}
	}

	// Stop session via DELETE /stream/hls/{id} and verify cleanup
	delReq, _ := http.NewRequest(http.MethodDelete, env.ts.URL+"/stream/hls/"+negData.SessionID, nil)
	delReq.Header.Set("Authorization", "Bearer "+env.token)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("delete hls session: %v", err)
	}
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on DELETE /stream/hls/{id}, got %d", delResp.StatusCode)
	}
	if _, err := os.Stat(workDir); !os.IsNotExist(err) {
		t.Fatalf("expected transcode directory %s to be deleted after DELETE, err=%v", workDir, err)
	}
}

func TestIntegrationRefreshRotationAndFSKEnforcement(t *testing.T) {
	env := setupTestEnv(t)

	// Refresh rotation: first refresh succeeds, reusing old refresh token fails (401)
	refreshBody, _ := json.Marshal(map[string]string{"refresh_token": env.refresh})
	resp1, err := http.Post(env.ts.URL+"/api/v1/auth/refresh", "application/json", bytes.NewReader(refreshBody))
	if err != nil {
		t.Fatalf("refresh #1: %v", err)
	}
	_ = resp1.Body.Close()
	if resp1.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on first refresh, got %d", resp1.StatusCode)
	}

	resp2, err := http.Post(env.ts.URL+"/api/v1/auth/refresh", "application/json", bytes.NewReader(refreshBody))
	if err != nil {
		t.Fatalf("refresh #2: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when reusing rotated refresh token, got %d", resp2.StatusCode)
	}

	// FSK Enforcement: create kids profile (max_fsk=6) and an FSK-18 movie
	var kidsProfile sqlcgen.Profile
	var adultMovie sqlcgen.MediaItem
	err = env.store.WithWriteLock(func(q *sqlcgen.Queries) error {
		var cErr error
		kidsProfile, cErr = q.CreateProfile(context.Background(), sqlcgen.CreateProfileParams{
			ID:              uuid.NewString(),
			UserID:          env.userID,
			Name:            "Kids",
			AvatarColor:     "#22C55E",
			MaxFsk:          6,
			PrefAudioLang:   "ger",
			PrefSubLang:     "ger",
			ForceSubEnabled: 1,
		})
		if cErr != nil {
			return cErr
		}
		adultMovie, cErr = q.UpsertMediaItem(context.Background(), sqlcgen.UpsertMediaItemParams{
			ID:        uuid.NewString(),
			Type:      "movie",
			Title:     "FSK 18 Action Movie",
			FilePath:  filepath.Join(env.mediaDir, "adult.mkv"),
			FskRating: 18,
			Container: "mkv",
		})
		return cErr
	})
	if err != nil {
		t.Fatalf("seed kids profile / adult movie: %v", err)
	}

	// Kids profile must NOT see FSK-18 movie in list
	listReq, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/api/v1/library/items?profile_id="+kidsProfile.ID, nil)
	listReq.Header.Set("Authorization", "Bearer "+env.token)
	listResp, err := http.DefaultClient.Do(listReq)
	if err != nil {
		t.Fatalf("kids list: %v", err)
	}
	defer listResp.Body.Close()
	var listData struct {
		Items []any `json:"items"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&listData)
	if len(listData.Items) != 0 {
		t.Fatalf("expected 0 items for kids profile (max_fsk=6), got %d", len(listData.Items))
	}

	// Direct item access with kids profile must return 403 Forbidden
	itemReq, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/v1/library/items/%s?profile_id=%s", env.ts.URL, adultMovie.ID, kidsProfile.ID), nil)
	itemReq.Header.Set("Authorization", "Bearer "+env.token)
	itemResp, err := http.DefaultClient.Do(itemReq)
	if err != nil {
		t.Fatalf("kids item get: %v", err)
	}
	_ = itemResp.Body.Close()
	if itemResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for FSK-18 item on FSK-6 profile, got %d", itemResp.StatusCode)
	}
}

func TestIntegrationSQLiteWALConcurrency100Goroutines(t *testing.T) {
	env := setupTestEnv(t)

	var item sqlcgen.MediaItem
	err := env.store.WithWriteLock(func(q *sqlcgen.Queries) error {
		var uErr error
		item, uErr = q.UpsertMediaItem(context.Background(), sqlcgen.UpsertMediaItemParams{
			ID:         uuid.NewString(),
			Type:       "movie",
			Title:      "Concurrency Test Film",
			FilePath:   filepath.Join(env.mediaDir, "concurrent.mkv"),
			DurationMs: 7_200_000,
			Container:  "mkv",
		})
		return uErr
	})
	if err != nil {
		t.Fatalf("seed item: %v", err)
	}

	const workers = 100
	var wg sync.WaitGroup
	errCh := make(chan error, workers*2)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ctx := context.Background()
			if err := env.store.WithWriteLock(func(q *sqlcgen.Queries) error {
				_, wErr := q.UpsertPlaybackState(ctx, sqlcgen.UpsertPlaybackStateParams{
					ProfileID:  env.profileID,
					MediaID:    item.ID,
					PositionMs: int64(idx * 1000),
					IsWatched:  0,
				})
				return wErr
			}); err != nil {
				errCh <- fmt.Errorf("write %d: %w", idx, err)
			}
			if _, err := env.store.ReadQueries().GetPlaybackState(ctx, sqlcgen.GetPlaybackStateParams{
				ProfileID: env.profileID,
				MediaID:   item.ID,
			}); err != nil {
				errCh <- fmt.Errorf("read %d: %w", idx, err)
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("SQLite WAL concurrency failure (possible SQLITE_BUSY): %v", err)
	}
}
