package config

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds runtime settings for kalenda-server.
type Config struct {
	ListenAddr       string
	DataDir          string
	DBPath           string
	MediaDirs        []string
	ImageCacheDir    string
	TranscodeDir     string
	BackupDir        string
	JWTSecret        string
	TMDBAPIKey       string
	HWAccel          string // vaapi | qsv | vulkan | software
	VAAPIDevice      string
	AdminUser        string
	AdminPass        string
	ScanWorkers      int
	EnableTrickplay  bool
	LogLevel         string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() Config {
	dataDir := envOr("KALENDA_DATA_DIR", "./data")
	transcodeDir := envOr("KALENDA_TRANSCODE_DIR", defaultTranscodeDir(dataDir))

	mediaRaw := envOr("KALENDA_MEDIA_DIRS", "./media")
	var mediaDirs []string
	for _, p := range strings.Split(mediaRaw, ",") {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			mediaDirs = append(mediaDirs, trimmed)
		}
	}

	jwtSecret := os.Getenv("KALENDA_JWT_SECRET")
	if jwtSecret == "" {
		jwtSecret = randomHex(32)
	}

	workers, err := strconv.Atoi(envOr("KALENDA_SCAN_WORKERS", "4"))
	if err != nil || workers < 1 {
		workers = 4
	}

	return Config{
		ListenAddr:      envOr("KALENDA_LISTEN_ADDR", ":8096"),
		DataDir:         dataDir,
		DBPath:          envOr("KALENDA_DB_PATH", filepath.Join(dataDir, "kalenda.db")),
		MediaDirs:       mediaDirs,
		ImageCacheDir:   envOr("KALENDA_IMAGE_CACHE_DIR", filepath.Join(dataDir, "cache", "images")),
		TranscodeDir:    transcodeDir,
		BackupDir:       envOr("KALENDA_BACKUP_DIR", filepath.Join(dataDir, "backups")),
		JWTSecret:       jwtSecret,
		TMDBAPIKey:      os.Getenv("KALENDA_TMDB_API_KEY"),
		HWAccel:         envOr("KALENDA_HWACCEL", "vaapi"),
		VAAPIDevice:     envOr("KALENDA_VAAPI_DEVICE", "/dev/dri/renderD128"),
		AdminUser:       envOr("KALENDA_ADMIN_USER", "admin"),
		AdminPass:       envOr("KALENDA_ADMIN_PASS", "kalenda123"),
		ScanWorkers:     workers,
		EnableTrickplay: envOr("KALENDA_ENABLE_TRICKPLAY", "false") == "true",
		LogLevel:        envOr("KALENDA_LOG_LEVEL", "info"),
	}
}

func defaultTranscodeDir(dataDir string) string {
	if info, err := os.Stat("/dev/shm"); err == nil && info.IsDir() {
		return "/dev/shm/kalenda"
	}
	return filepath.Join(dataDir, "transcode")
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
