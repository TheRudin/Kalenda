package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/TheRudin/Kalenda/server/internal/auth"
	"github.com/TheRudin/Kalenda/server/internal/config"
	"github.com/TheRudin/Kalenda/server/internal/db"
	"github.com/TheRudin/Kalenda/server/internal/db/sqlcgen"
	"github.com/TheRudin/Kalenda/server/internal/decision"
	"github.com/TheRudin/Kalenda/server/internal/metadata"
	"github.com/TheRudin/Kalenda/server/internal/scanner"
	"github.com/TheRudin/Kalenda/server/internal/transcode"
	"github.com/TheRudin/Kalenda/server/internal/webhook"
	"github.com/TheRudin/Kalenda/server/internal/webui"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
)

type ctxKey string

const claimsCtxKey ctxKey = "kalenda_claims"

// Server wires all Kalenda HTTP, OpenAPI 3.1, streaming, and embedded Web-UI handlers.
type Server struct {
	cfg      config.Config
	store    *db.Store
	authSvc  *auth.Service
	scanner  *scanner.Scanner
	scraper  *metadata.Scraper
	trans    *transcode.Manager
	webhooks *webhook.Dispatcher
	logger   *slog.Logger

	Router chi.Router
	API    huma.API
}

// NewServer constructs the full Kalenda HTTP router and OpenAPI 3.1 Huma specification.
func NewServer(
	cfg config.Config,
	store *db.Store,
	authSvc *auth.Service,
	scan *scanner.Scanner,
	scraper *metadata.Scraper,
	trans *transcode.Manager,
	webhooks *webhook.Dispatcher,
	logger *slog.Logger,
) *Server {
	if logger == nil {
		logger = slog.Default()
	}

	r := chi.NewRouter()
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(corsMiddleware)

	humaCfg := huma.DefaultConfig("Kalenda Media Server API", "1.0.0")
	humaCfg.Info.Description = "High-performance self-hosted 4K HEVC 10-bit HDR media server (Direct-Play-First, GPU Transcoding Fallback)."
	humaCfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"bearerAuth": {
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "JWT",
		},
	}

	humaAPI := humachi.New(r, humaCfg)

	s := &Server{
		cfg:      cfg,
		store:    store,
		authSvc:  authSvc,
		scanner:  scan,
		scraper:  scraper,
		trans:    trans,
		webhooks: webhooks,
		logger:   logger,
		Router:   r,
		API:      humaAPI,
	}

	s.registerOpenAPIRoutes()
	s.registerStreamingRoutes()
	r.Handle("/*", webui.Handler())

	return s
}

// SeedAdmin ensures at least one admin user and default profile exist on initial boot.
func (s *Server) SeedAdmin(ctx context.Context) error {
	count, err := s.store.ReadQueries().CountUsers(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	hash, err := auth.HashPassword(s.cfg.AdminPass)
	if err != nil {
		return err
	}

	return s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
		user, err := q.CreateUser(ctx, sqlcgen.CreateUserParams{
			ID:           uuid.NewString(),
			Username:     s.cfg.AdminUser,
			PasswordHash: hash,
			Role:         "admin",
		})
		if err != nil {
			return err
		}
		_, err = q.CreateProfile(ctx, sqlcgen.CreateProfileParams{
			ID:              uuid.NewString(),
			UserID:          user.ID,
			Name:            "Hauptprofil",
			AvatarColor:     "#9333EA",
			MaxFsk:          18,
			PrefAudioLang:   "ger",
			PrefSubLang:     "ger",
			ForceSubEnabled: 1,
		})
		return err
	})
}

func (s *Server) authenticateRequest(r *http.Request) (*auth.Claims, error) {
	token := extractToken(r)
	if token == "" {
		return nil, auth.ErrInvalidToken
	}
	return s.authSvc.VerifyToken(token, "access")
}

func (s *Server) authenticateContext(ctx context.Context, authHeader string) (*auth.Claims, error) {
	if claims, ok := ctx.Value(claimsCtxKey).(*auth.Claims); ok && claims != nil {
		return claims, nil
	}
	raw := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	if raw == "" || raw == authHeader {
		return nil, huma.Error401Unauthorized("missing or invalid bearer token")
	}
	claims, err := s.authSvc.VerifyToken(raw, "access")
	if err != nil {
		return nil, huma.Error401Unauthorized("invalid or expired token")
	}
	return claims, nil
}

func extractToken(r *http.Request) string {
	hdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(hdr), "bearer ") {
		return strings.TrimSpace(hdr[7:])
	}
	if q := strings.TrimSpace(r.URL.Query().Get("token")); q != "" {
		return q
	}
	return ""
}

// --- DTOs ---

type AuthHeader struct {
	Authorization string `header:"Authorization" doc:"Bearer JWT access token"`
}

type HealthResponse struct {
	Body struct {
		Status       string `json:"status"`
		Version      string `json:"version"`
		HWAccel      string `json:"hw_accel"`
		TranscodeDir string `json:"transcode_dir"`
	}
}

type LoginInput struct {
	Body struct {
		Username string `json:"username" required:"true" minLength:"1"`
		Password string `json:"password" required:"true" minLength:"1"`
	}
}

type UserDTO struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

type ProfileDTO struct {
	ID              string `json:"id"`
	UserID          string `json:"user_id"`
	Name            string `json:"name"`
	AvatarColor     string `json:"avatar_color"`
	MaxFSK          int64  `json:"max_fsk"`
	PrefAudioLang   string `json:"pref_audio_lang"`
	PrefSubLang     string `json:"pref_sub_lang"`
	ForceSubEnabled bool   `json:"force_sub_enabled"`
}

type AuthResponse struct {
	Body struct {
		AccessToken  string       `json:"access_token"`
		RefreshToken string       `json:"refresh_token"`
		ExpiresAt    time.Time    `json:"expires_at"`
		User         UserDTO      `json:"user"`
		Profiles     []ProfileDTO `json:"profiles"`
	}
}

type RefreshInput struct {
	Body struct {
		RefreshToken string `json:"refresh_token" required:"true"`
	}
}

type MeResponse struct {
	Body struct {
		User     UserDTO      `json:"user"`
		Profiles []ProfileDTO `json:"profiles"`
	}
}

type ProfilesResponse struct {
	Body struct {
		Profiles []ProfileDTO `json:"profiles"`
	}
}

type CreateProfileInput struct {
	AuthHeader
	Body struct {
		Name            string `json:"name" required:"true" minLength:"1"`
		AvatarColor     string `json:"avatar_color" default:"#9333EA"`
		MaxFSK          int64  `json:"max_fsk" default:"18" minimum:"0" maximum:"18"`
		PrefAudioLang   string `json:"pref_audio_lang" default:"ger"`
		PrefSubLang     string `json:"pref_sub_lang" default:"ger"`
		ForceSubEnabled bool   `json:"force_sub_enabled" default:"true"`
	}
}

type UpdateProfileInput struct {
	AuthHeader
	ID   string `path:"id"`
	Body struct {
		Name            string `json:"name" required:"true" minLength:"1"`
		AvatarColor     string `json:"avatar_color" default:"#9333EA"`
		MaxFSK          int64  `json:"max_fsk" minimum:"0" maximum:"18"`
		PrefAudioLang   string `json:"pref_audio_lang" default:"ger"`
		PrefSubLang     string `json:"pref_sub_lang" default:"ger"`
		ForceSubEnabled bool   `json:"force_sub_enabled"`
	}
}

type ProfileSingleResponse struct {
	Body ProfileDTO
}

type DeleteByIDInput struct {
	AuthHeader
	ID string `path:"id"`
}

type StatusResponse struct {
	Body struct {
		Status  string `json:"status"`
		Message string `json:"message,omitempty"`
	}
}

type MediaStreamDTO struct {
	ID           string `json:"id"`
	StreamIndex  int64  `json:"stream_index"`
	StreamType   string `json:"stream_type"`
	Codec        string `json:"codec"`
	Profile      string `json:"profile"`
	Language     string `json:"language"`
	Title        string `json:"title"`
	BitDepth     int64  `json:"bit_depth"`
	HDRFormat    string `json:"hdr_format"`
	Channels     int64  `json:"channels"`
	IsForced     bool   `json:"is_forced"`
	IsDefault    bool   `json:"is_default"`
	ExternalPath string `json:"external_path,omitempty"`
}

type MediaItemDTO struct {
	ID             string           `json:"id"`
	Type           string           `json:"type"`
	Title          string           `json:"title"`
	Overview       string           `json:"overview"`
	Year           int64            `json:"year"`
	SeriesID       string           `json:"series_id,omitempty"`
	SeasonNumber   int64            `json:"season_number"`
	EpisodeNumber  int64            `json:"episode_number"`
	FileSize       int64            `json:"file_size"`
	DurationMs     int64            `json:"duration_ms"`
	BitrateBps     int64            `json:"bitrate_bps"`
	Width          int64            `json:"width"`
	Height         int64            `json:"height"`
	Container      string           `json:"container"`
	TMDBID         int64            `json:"tmdb_id"`
	FSKRating      int64            `json:"fsk_rating"`
	PosterPath     string           `json:"poster_path"`
	BackdropPath   string           `json:"backdrop_path"`
	TrickplayPath  string           `json:"trickplay_path"`
	IntroStartMs   int64            `json:"intro_start_ms"`
	IntroEndMs     int64            `json:"intro_end_ms"`
	CreditsStartMs int64            `json:"credits_start_ms"`
	AddedAt        time.Time        `json:"added_at"`
	PositionMs     int64            `json:"position_ms"`
	IsWatched      bool             `json:"is_watched"`
	Streams        []MediaStreamDTO `json:"streams"`
	NextEpisodeID  string           `json:"next_episode_id,omitempty"`
}

type ListItemsInput struct {
	AuthHeader
	ProfileID string `query:"profile_id" doc:"Active profile ID for FSK filtering and progress"`
	Type      string `query:"type" doc:"Filter by movie or episode"`
	Query     string `query:"q" doc:"Case-insensitive search term"`
	Limit     int64  `query:"limit" default:"60" minimum:"1" maximum:"200"`
	Offset    int64  `query:"offset" default:"0" minimum:"0"`
}

type ListItemsResponse struct {
	Body struct {
		Items []MediaItemDTO `json:"items"`
		Total int            `json:"total"`
	}
}

type SeriesDTO struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Overview     string `json:"overview"`
	Year         int64  `json:"year"`
	TMDBID       int64  `json:"tmdb_id"`
	FSKRating    int64  `json:"fsk_rating"`
	PosterPath   string `json:"poster_path"`
	BackdropPath string `json:"backdrop_path"`
	SeasonCount  int64  `json:"season_count"`
	EpisodeCount int64  `json:"episode_count"`
}

type SeasonDTO struct {
	SeasonNumber int64          `json:"season_number"`
	Episodes     []MediaItemDTO `json:"episodes"`
}

type SeriesDetailDTO struct {
	SeriesDTO
	Seasons       []SeasonDTO   `json:"seasons"`
	NextEpisodeID string        `json:"next_episode_id,omitempty"`
}

type ListSeriesInput struct {
	AuthHeader
	ProfileID string `query:"profile_id"`
	Query     string `query:"q"`
	Limit     int64  `query:"limit" default:"60" minimum:"1" maximum:"200"`
	Offset    int64  `query:"offset" default:"0" minimum:"0"`
}

type ListSeriesResponse struct {
	Body struct {
		Series []SeriesDTO `json:"series"`
		Total  int         `json:"total"`
	}
}

type GetSeriesInput struct {
	AuthHeader
	ID        string `path:"id"`
	ProfileID string `query:"profile_id"`
}

type GetSeriesResponse struct {
	Body SeriesDetailDTO
}

type GetItemInput struct {
	AuthHeader
	ID        string `path:"id"`
	ProfileID string `query:"profile_id"`
}

type GetItemResponse struct {
	Body MediaItemDTO
}

type ContinueWatchingInput struct {
	AuthHeader
	ProfileID string `query:"profile_id" required:"true"`
	Limit     int64  `query:"limit" default:"20" minimum:"1" maximum:"50"`
}

type ScanInput struct {
	AuthHeader
	Async bool `query:"async" doc:"Run scan in background to avoid HTTP timeouts on large libraries"`
}

type ScanResponse struct {
	Body scanner.ScanStats
}

type RematchInput struct {
	AuthHeader
	ID   string `path:"id"`
	Body struct {
		TMDBID int64  `json:"tmdb_id"`
		Query  string `json:"query"`
	}
}

type NegotiateInput struct {
	AuthHeader
	Body struct {
		MediaID      string                      `json:"media_id" required:"true"`
		ProfileID    string                      `json:"profile_id"`
		StartSeconds float64                     `json:"start_seconds" minimum:"0"`
		Capabilities decision.ClientCapabilities `json:"capabilities" required:"true"`
	}
}

type NegotiateResponse struct {
	Body struct {
		SessionID   string          `json:"session_id"`
		StreamURL   string          `json:"stream_url"`
		Decision    decision.Result `json:"decision"`
		SubtitleURL string          `json:"subtitle_url,omitempty"`
	}
}

type ProgressInput struct {
	AuthHeader
	Body struct {
		ProfileID  string `json:"profile_id" required:"true"`
		MediaID    string `json:"media_id" required:"true"`
		PositionMs int64  `json:"position_ms" minimum:"0"`
		IsWatched  bool   `json:"is_watched"`
		Event      string `json:"event" doc:"Optional webhook trigger: playback.start, playback.pause, playback.stop"`
	}
}

type ProgressResponse struct {
	Body struct {
		ProfileID  string    `json:"profile_id"`
		MediaID    string    `json:"media_id"`
		PositionMs int64     `json:"position_ms"`
		IsWatched  bool      `json:"is_watched"`
		UpdatedAt  time.Time `json:"updated_at"`
	}
}

type AdminSessionsResponse struct {
	Body struct {
		Sessions       []transcode.SessionInfo `json:"sessions"`
		ShmDir         string                  `json:"shm_dir"`
		ShmUsedBytes   int64                   `json:"shm_used_bytes"`
		MemoryAllocMB  float64                 `json:"memory_alloc_mb"`
		ActiveDirect   int                     `json:"active_direct"`
		ActiveRemux    int                     `json:"active_remux"`
		ActiveTranscod int                     `json:"active_transcode"`
	}
}

type KillSessionInput struct {
	AuthHeader
	SessionID string `path:"session_id"`
}

type BackupResponse struct {
	Body struct {
		BackupPath string    `json:"backup_path"`
		CreatedAt  time.Time `json:"created_at"`
	}
}

type WebhookDTO struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Events  string `json:"events"`
	Enabled bool   `json:"enabled"`
}

type ListWebhooksResponse struct {
	Body struct {
		Webhooks []WebhookDTO `json:"webhooks"`
	}
}

type CreateWebhookInput struct {
	AuthHeader
	Body struct {
		Name   string `json:"name" required:"true"`
		URL    string `json:"url" required:"true"`
		Secret string `json:"secret"`
		Events string `json:"events" default:"playback.start,playback.pause,playback.stop"`
	}
}

type WebhookSingleResponse struct {
	Body WebhookDTO
}

type AdminSettingsResponse struct {
	Body struct {
		TMDBConfigured bool `json:"tmdb_configured"`
	}
}

type UpdateAdminSettingsInput struct {
	AuthHeader
	Body struct {
		TMDBAPIKey string `json:"tmdb_api_key"`
	}
}

type EnrichResponse struct {
	Body struct {
		Enriched int `json:"enriched"`
		Failed   int `json:"failed"`
	}
}

func (s *Server) registerOpenAPIRoutes() {
	// Health
	huma.Register(s.API, huma.Operation{
		OperationID: "getHealth",
		Method:      http.MethodGet,
		Path:        "/api/v1/health",
		Summary:     "Server health check",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*HealthResponse, error) {
		resp := &HealthResponse{}
		resp.Body.Status = "ok"
		resp.Body.Version = "1.0.0"
		resp.Body.HWAccel = string(s.trans.EffectiveHWAccel())
		resp.Body.TranscodeDir = s.trans.BaseDir()
		return resp, nil
	})

	// Auth: Login
	huma.Register(s.API, huma.Operation{
		OperationID: "authLogin",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/login",
		Summary:     "Authenticate with username and password (Argon2id + JWT)",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *LoginInput) (*AuthResponse, error) {
		user, err := s.store.ReadQueries().GetUserByUsername(ctx, input.Body.Username)
		if err != nil {
			return nil, huma.Error401Unauthorized("invalid credentials")
		}
		ok, err := auth.VerifyPassword(input.Body.Password, user.PasswordHash)
		debug.FreeOSMemory()
		if err != nil || !ok {
			return nil, huma.Error401Unauthorized("invalid credentials")
		}
		return s.issueAuthResponse(ctx, user)
	})

	// Auth: Refresh (with token rotation)
	huma.Register(s.API, huma.Operation{
		OperationID: "authRefresh",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/refresh",
		Summary:     "Rotate refresh token and issue a fresh JWT pair",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *RefreshInput) (*AuthResponse, error) {
		claims, err := s.authSvc.VerifyToken(input.Body.RefreshToken, "refresh")
		if err != nil {
			return nil, huma.Error401Unauthorized("invalid or expired refresh token")
		}
		hash := auth.HashToken(input.Body.RefreshToken)
		stored, err := s.store.ReadQueries().GetRefreshTokenByHash(ctx, hash)
		if err != nil || stored.RevokedAt.Valid || time.Now().UTC().After(stored.ExpiresAt) {
			return nil, huma.Error401Unauthorized("refresh token revoked or expired")
		}
		// Revoke old refresh token (strict rotation)
		_ = s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
			return q.RevokeRefreshToken(ctx, stored.ID)
		})
		user, err := s.store.ReadQueries().GetUserByID(ctx, claims.UserID)
		if err != nil {
			return nil, huma.Error401Unauthorized("user not found")
		}
		return s.issueAuthResponse(ctx, user)
	})

	// Auth: Me
	huma.Register(s.API, huma.Operation{
		OperationID: "authMe",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/me",
		Summary:     "Get current authenticated user and profiles",
		Tags:        []string{"Auth"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *AuthHeader) (*MeResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		profiles, err := s.store.ReadQueries().ListProfilesByUser(ctx, claims.UserID)
		if err != nil {
			return nil, huma.Error500InternalServerError("load profiles", err)
		}
		resp := &MeResponse{}
		resp.Body.User = UserDTO{ID: claims.UserID, Username: claims.Username, Role: claims.Role}
		resp.Body.Profiles = mapProfiles(profiles)
		return resp, nil
	})

	// Profiles CRUD
	huma.Register(s.API, huma.Operation{
		OperationID: "listProfiles",
		Method:      http.MethodGet,
		Path:        "/api/v1/profiles",
		Summary:     "List user profiles",
		Tags:        []string{"Profiles"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *AuthHeader) (*ProfilesResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		profiles, err := s.store.ReadQueries().ListProfilesByUser(ctx, claims.UserID)
		if err != nil {
			return nil, huma.Error500InternalServerError("list profiles", err)
		}
		resp := &ProfilesResponse{}
		resp.Body.Profiles = mapProfiles(profiles)
		return resp, nil
	})

	huma.Register(s.API, huma.Operation{
		OperationID: "createProfile",
		Method:      http.MethodPost,
		Path:        "/api/v1/profiles",
		Summary:     "Create a viewing profile with FSK and language preferences",
		Tags:        []string{"Profiles"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *CreateProfileInput) (*ProfileSingleResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		var created sqlcgen.Profile
		err = s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
			var cErr error
			created, cErr = q.CreateProfile(ctx, sqlcgen.CreateProfileParams{
				ID:              uuid.NewString(),
				UserID:          claims.UserID,
				Name:            input.Body.Name,
				AvatarColor:     defaultStr(input.Body.AvatarColor, "#9333EA"),
				MaxFsk:          input.Body.MaxFSK,
				PrefAudioLang:   defaultStr(input.Body.PrefAudioLang, "ger"),
				PrefSubLang:     defaultStr(input.Body.PrefSubLang, "ger"),
				ForceSubEnabled: boolToInt(input.Body.ForceSubEnabled),
			})
			return cErr
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("create profile", err)
		}
		return &ProfileSingleResponse{Body: mapProfile(created)}, nil
	})

	huma.Register(s.API, huma.Operation{
		OperationID: "updateProfile",
		Method:      http.MethodPut,
		Path:        "/api/v1/profiles/{id}",
		Summary:     "Update profile preferences and max FSK rating",
		Tags:        []string{"Profiles"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *UpdateProfileInput) (*ProfileSingleResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		var updated sqlcgen.Profile
		err = s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
			var uErr error
			updated, uErr = q.UpdateProfile(ctx, sqlcgen.UpdateProfileParams{
				Name:            input.Body.Name,
				AvatarColor:     defaultStr(input.Body.AvatarColor, "#9333EA"),
				MaxFsk:          input.Body.MaxFSK,
				PrefAudioLang:   defaultStr(input.Body.PrefAudioLang, "ger"),
				PrefSubLang:     defaultStr(input.Body.PrefSubLang, "ger"),
				ForceSubEnabled: boolToInt(input.Body.ForceSubEnabled),
				ID:              input.ID,
				UserID:          claims.UserID,
			})
			return uErr
		})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, huma.Error404NotFound("profile not found")
			}
			return nil, huma.Error500InternalServerError("update profile", err)
		}
		return &ProfileSingleResponse{Body: mapProfile(updated)}, nil
	})

	huma.Register(s.API, huma.Operation{
		OperationID: "deleteProfile",
		Method:      http.MethodDelete,
		Path:        "/api/v1/profiles/{id}",
		Summary:     "Delete a viewing profile",
		Tags:        []string{"Profiles"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *DeleteByIDInput) (*StatusResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		err = s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
			return q.DeleteProfile(ctx, sqlcgen.DeleteProfileParams{ID: input.ID, UserID: claims.UserID})
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("delete profile", err)
		}
		resp := &StatusResponse{}
		resp.Body.Status = "deleted"
		return resp, nil
	})

	// Library: List items (with strict max_fsk enforcement)
	huma.Register(s.API, huma.Operation{
		OperationID: "listLibraryItems",
		Method:      http.MethodGet,
		Path:        "/api/v1/library/items",
		Summary:     "List movies and episodes filtered by profile max_fsk, type, and search query",
		Tags:        []string{"Library"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *ListItemsInput) (*ListItemsResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		profile, err := s.resolveProfile(ctx, claims.UserID, input.ProfileID)
		if err != nil {
			return nil, err
		}

		items, err := s.store.ReadQueries().ListMediaItems(ctx, sqlcgen.ListMediaItemsParams{
			FskRating: profile.MaxFsk,
			Column2:   input.Type,
			Type:      input.Type,
			Column4:   input.Query,
			LOWER:     input.Query,
			Limit:     input.Limit,
			Offset:    input.Offset,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list media items", err)
		}

		dtos := make([]MediaItemDTO, 0, len(items))
		for _, item := range items {
			dtos = append(dtos, s.hydrateMediaItem(ctx, item, profile))
		}
		resp := &ListItemsResponse{}
		resp.Body.Items = dtos
		resp.Body.Total = len(dtos)
		return resp, nil
	})

	// Library: List Series (grouped cleanly — one card per show!)
	huma.Register(s.API, huma.Operation{
		OperationID: "listLibrarySeries",
		Method:      http.MethodGet,
		Path:        "/api/v1/library/series",
		Summary:     "List TV series grouped with season and episode counts",
		Tags:        []string{"Library"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *ListSeriesInput) (*ListSeriesResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		profile, err := s.resolveProfile(ctx, claims.UserID, input.ProfileID)
		if err != nil {
			return nil, err
		}
		rows, err := s.store.ReadQueries().ListSeries(ctx, sqlcgen.ListSeriesParams{
			FskRating:   profile.MaxFsk,
			FskRating_2: profile.MaxFsk,
			Column3:     input.Query,
			LOWER:       input.Query,
			Limit:       input.Limit,
			Offset:      input.Offset,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list series", err)
		}
		out := make([]SeriesDTO, 0, len(rows))
		for _, r := range rows {
			out = append(out, SeriesDTO{
				ID:           r.ID,
				Title:        r.Title,
				Overview:     r.Overview,
				Year:         r.Year,
				TMDBID:       r.TmdbID,
				FSKRating:    r.FskRating,
				PosterPath:   r.PosterPath,
				BackdropPath: r.BackdropPath,
				SeasonCount:  r.SeasonCount,
				EpisodeCount: r.EpisodeCount,
			})
		}
		resp := &ListSeriesResponse{}
		resp.Body.Series = out
		resp.Body.Total = len(out)
		return resp, nil
	})

	// Library: Get Series Detail with grouped Seasons & Episodes
	huma.Register(s.API, huma.Operation{
		OperationID: "getLibrarySeries",
		Method:      http.MethodGet,
		Path:        "/api/v1/library/series/{id}",
		Summary:     "Get a TV series with grouped seasons and ordered episodes",
		Tags:        []string{"Library"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *GetSeriesInput) (*GetSeriesResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		profile, err := s.resolveProfile(ctx, claims.UserID, input.ProfileID)
		if err != nil {
			return nil, err
		}
		ser, err := s.store.ReadQueries().GetSeriesByID(ctx, input.ID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, huma.Error404NotFound("series not found")
			}
			return nil, huma.Error500InternalServerError("get series", err)
		}
		if ser.FskRating > profile.MaxFsk {
			return nil, huma.Error403Forbidden("series exceeds profile FSK limit")
		}
		epRows, err := s.store.ReadQueries().ListEpisodesBySeriesID(ctx, sqlcgen.ListEpisodesBySeriesIDParams{
			SeriesID:  sql.NullString{String: ser.ID, Valid: true},
			FskRating: profile.MaxFsk,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list series episodes", err)
		}

		seasonMap := make(map[int64][]MediaItemDTO)
		var seasonOrder []int64
		var nextEpID string
		for _, ep := range epRows {
			dto := s.hydrateMediaItem(ctx, ep, profile)
			if _, exists := seasonMap[ep.SeasonNumber]; !exists {
				seasonOrder = append(seasonOrder, ep.SeasonNumber)
			}
			seasonMap[ep.SeasonNumber] = append(seasonMap[ep.SeasonNumber], dto)
			if nextEpID == "" && !dto.IsWatched {
				nextEpID = dto.ID
			}
		}
		if nextEpID == "" && len(epRows) > 0 {
			nextEpID = epRows[0].ID
		}

		seasons := make([]SeasonDTO, 0, len(seasonOrder))
		for _, sNum := range seasonOrder {
			seasons = append(seasons, SeasonDTO{
				SeasonNumber: sNum,
				Episodes:     seasonMap[sNum],
			})
		}

		return &GetSeriesResponse{
			Body: SeriesDetailDTO{
				SeriesDTO: SeriesDTO{
					ID:           ser.ID,
					Title:        ser.Title,
					Overview:     ser.Overview,
					Year:         ser.Year,
					TMDBID:       ser.TmdbID,
					FSKRating:    ser.FskRating,
					PosterPath:   ser.PosterPath,
					BackdropPath: ser.BackdropPath,
					SeasonCount:  int64(len(seasons)),
					EpisodeCount: int64(len(epRows)),
				},
				Seasons:       seasons,
				NextEpisodeID: nextEpID,
			},
		}, nil
	})

	// Library: Get single item (enforces max_fsk!)
	huma.Register(s.API, huma.Operation{
		OperationID: "getLibraryItem",
		Method:      http.MethodGet,
		Path:        "/api/v1/library/items/{id}",
		Summary:     "Get media item details, streams, chapters, and next episode",
		Tags:        []string{"Library"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *GetItemInput) (*GetItemResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		profile, err := s.resolveProfile(ctx, claims.UserID, input.ProfileID)
		if err != nil {
			return nil, err
		}
		item, err := s.store.ReadQueries().GetMediaItemByID(ctx, input.ID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, huma.Error404NotFound("media item not found")
			}
			return nil, huma.Error500InternalServerError("get media item", err)
		}
		if item.FskRating > profile.MaxFsk {
			return nil, huma.Error403Forbidden(fmt.Sprintf("item rated FSK-%d exceeds profile limit FSK-%d", item.FskRating, profile.MaxFsk))
		}
		return &GetItemResponse{Body: s.hydrateMediaItem(ctx, item, profile)}, nil
	})

	// Library: Continue Watching
	huma.Register(s.API, huma.Operation{
		OperationID: "listContinueWatching",
		Method:      http.MethodGet,
		Path:        "/api/v1/library/continue-watching",
		Summary:     "List in-progress items for the active profile",
		Tags:        []string{"Library"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *ContinueWatchingInput) (*ListItemsResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		profile, err := s.resolveProfile(ctx, claims.UserID, input.ProfileID)
		if err != nil {
			return nil, err
		}
		rows, err := s.store.ReadQueries().ListContinueWatching(ctx, sqlcgen.ListContinueWatchingParams{
			ProfileID: profile.ID,
			FskRating: profile.MaxFsk,
			Limit:     input.Limit,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list continue watching", err)
		}
		dtos := make([]MediaItemDTO, 0, len(rows))
		for _, r := range rows {
			streams, _ := s.store.ReadQueries().ListMediaStreamsByMediaID(ctx, r.ID)
			dtos = append(dtos, MediaItemDTO{
				ID:             r.ID,
				Type:           r.Type,
				Title:          r.Title,
				Overview:       r.Overview,
				Year:           r.Year,
				SeriesID:       r.SeriesID.String,
				SeasonNumber:   r.SeasonNumber,
				EpisodeNumber:  r.EpisodeNumber,
				FileSize:       r.FileSize,
				DurationMs:     r.DurationMs,
				BitrateBps:     r.BitrateBps,
				Width:          r.Width,
				Height:         r.Height,
				Container:      r.Container,
				TMDBID:         r.TmdbID,
				FSKRating:      r.FskRating,
				PosterPath:     r.PosterPath,
				BackdropPath:   r.BackdropPath,
				TrickplayPath:  r.TrickplayPath,
				IntroStartMs:   r.IntroStartMs,
				IntroEndMs:     r.IntroEndMs,
				CreditsStartMs: r.CreditsStartMs,
				AddedAt:        r.AddedAt,
				PositionMs:     r.PositionMs,
				IsWatched:      r.IsWatched != 0,
				Streams:        mapStreams(streams),
			})
		}
		resp := &ListItemsResponse{}
		resp.Body.Items = dtos
		resp.Body.Total = len(dtos)
		return resp, nil
	})

	// Library: Scan (supports ?async=true for large Unraid libraries so HTTP never times out or stacks)
	huma.Register(s.API, huma.Operation{
		OperationID: "triggerLibraryScan",
		Method:      http.MethodPost,
		Path:        "/api/v1/library/scan",
		Summary:     "Trigger a parallel filesystem media scan (Admin)",
		Tags:        []string{"Library"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *ScanInput) (*ScanResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		if claims.Role != "admin" {
			return nil, huma.Error403Forbidden("admin role required")
		}
		if input.Async {
			s.scanner.StartAsync()
			return &ScanResponse{Body: s.scanner.Status()}, nil
		}
		stats, err := s.scanner.ScanAll(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("scan library", err)
		}
		if s.scraper != nil {
			go s.scraper.EnrichMissing(context.Background())
		}
		return &ScanResponse{Body: stats}, nil
	})

	// Library: Live Scan Progress Status
	huma.Register(s.API, huma.Operation{
		OperationID: "getLibraryScanStatus",
		Method:      http.MethodGet,
		Path:        "/api/v1/library/scan/status",
		Summary:     "Get live media scan progress (Admin)",
		Tags:        []string{"Library"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *AuthHeader) (*ScanResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		if claims.Role != "admin" {
			return nil, huma.Error403Forbidden("admin role required")
		}
		return &ScanResponse{Body: s.scanner.Status()}, nil
	})

	// Library: Enrich all missing covers & metadata
	huma.Register(s.API, huma.Operation{
		OperationID: "enrichLibraryMetadata",
		Method:      http.MethodPost,
		Path:        "/api/v1/library/enrich",
		Summary:     "Automatically download missing covers and metadata (TMDB + automatic fallback)",
		Tags:        []string{"Library"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *AuthHeader) (*EnrichResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		if claims.Role != "admin" {
			return nil, huma.Error403Forbidden("admin role required")
		}
		enriched, failed := s.scraper.EnrichMissing(ctx)
		resp := &EnrichResponse{}
		resp.Body.Enriched = enriched
		resp.Body.Failed = failed
		return resp, nil
	})

	// Library: Manual TMDB Rematch
	huma.Register(s.API, huma.Operation{
		OperationID: "rematchLibraryItem",
		Method:      http.MethodPut,
		Path:        "/api/v1/library/items/{id}/rematch",
		Summary:     "Manually rematch a media item against TMDB (Admin)",
		Tags:        []string{"Library"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *RematchInput) (*GetItemResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		if claims.Role != "admin" {
			return nil, huma.Error403Forbidden("admin role required")
		}
		updated, err := s.scraper.RematchItem(ctx, input.ID, input.Body.TMDBID, input.Body.Query)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, huma.Error404NotFound("media item not found")
			}
			return nil, huma.Error500InternalServerError("rematch item", err)
		}
		profile, _ := s.resolveProfile(ctx, claims.UserID, "")
		return &GetItemResponse{Body: s.hydrateMediaItem(ctx, updated, profile)}, nil
	})

	// Playback: Negotiate (Deterministic 4-Stage Decision Engine)
	huma.Register(s.API, huma.Operation{
		OperationID: "negotiatePlayback",
		Method:      http.MethodPost,
		Path:        "/api/v1/playback/negotiate",
		Summary:     "Negotiate Direct Play vs Remux vs Audio Transcode vs GPU Tone-Mapped HLS",
		Tags:        []string{"Playback"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *NegotiateInput) (*NegotiateResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		profile, err := s.resolveProfile(ctx, claims.UserID, input.Body.ProfileID)
		if err != nil {
			return nil, err
		}
		item, err := s.store.ReadQueries().GetMediaItemByID(ctx, input.Body.MediaID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, huma.Error404NotFound("media item not found")
			}
			return nil, huma.Error500InternalServerError("get media item", err)
		}
		if item.FskRating > profile.MaxFsk {
			return nil, huma.Error403Forbidden("item blocked by profile FSK limit")
		}

		dbStreams, err := s.store.ReadQueries().ListMediaStreamsByMediaID(ctx, item.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError("list media streams", err)
		}

		profileStreams := make([]decision.StreamInfo, 0, len(dbStreams))
		for _, st := range dbStreams {
			profileStreams = append(profileStreams, decision.StreamInfo{
				ID:           st.ID,
				StreamIndex:  int(st.StreamIndex),
				StreamType:   st.StreamType,
				Codec:        st.Codec,
				Language:     st.Language,
				BitDepth:     int(st.BitDepth),
				HDRFormat:    st.HdrFormat,
				Channels:     int(st.Channels),
				IsForced:     st.IsForced != 0,
				IsDefault:    st.IsDefault != 0,
				ExternalPath: st.ExternalPath,
			})
		}

		res := decision.Evaluate(
			decision.MediaProfile{
				Container:  item.Container,
				BitrateBps: item.BitrateBps,
				Width:      int(item.Width),
				Height:     int(item.Height),
				Streams:    profileStreams,
			},
			input.Body.Capabilities,
			decision.ProfilePreferences{
				PrefAudioLang:   profile.PrefAudioLang,
				PrefSubLang:     profile.PrefSubLang,
				ForceSubEnabled: profile.ForceSubEnabled != 0,
			},
		)

		resp := &NegotiateResponse{}
		resp.Body.Decision = res
		if res.SelectedSubtitle != nil && res.SelectedSubtitle.ExternalPath != "" {
			resp.Body.SubtitleURL = fmt.Sprintf("/stream/subtitles/%s/%s", item.ID, res.SelectedSubtitle.ID)
		}

		if res.Mode == decision.ModeDirectPlay {
			sid := s.trans.RegisterDirectPlay(item.ID, item.Title, claims.Username, profile.Name, input.Body.Capabilities.Platform, item.BitrateBps)
			resp.Body.SessionID = sid
			resp.Body.StreamURL = fmt.Sprintf("/stream/direct/%s", item.ID)
		} else {
			audioIdx := -1
			if res.SelectedAudio != nil {
				audioIdx = res.SelectedAudio.StreamIndex
			}
			sess, err := s.trans.StartHLSSession(transcode.StartSessionRequest{
				MediaID:          item.ID,
				MediaTitle:       item.Title,
				InputPath:        item.FilePath,
				Username:         claims.Username,
				ProfileName:      profile.Name,
				Client:           input.Body.Capabilities.Platform,
				Decision:         res,
				StartSeconds:     input.Body.StartSeconds,
				AudioStreamIndex: audioIdx,
			})
			if err != nil {
				return nil, huma.Error500InternalServerError("start transcode session", err)
			}
			resp.Body.SessionID = sess.SessionID
			resp.Body.StreamURL = fmt.Sprintf("/stream/hls/%s/master.m3u8", sess.SessionID)
		}

		if s.webhooks != nil {
			s.webhooks.Emit(webhook.Event{
				Type:        "playback.start",
				MediaID:     item.ID,
				MediaTitle:  item.Title,
				ProfileID:   profile.ID,
				ProfileName: profile.Name,
				PositionMs:  int64(input.Body.StartSeconds * 1000),
			})
		}

		return resp, nil
	})

	// Playback: Progress Sync
	huma.Register(s.API, huma.Operation{
		OperationID: "updatePlaybackProgress",
		Method:      http.MethodPost,
		Path:        "/api/v1/playback/progress",
		Summary:     "Sync playback position and watched status for a profile",
		Tags:        []string{"Playback"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *ProgressInput) (*ProgressResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		profile, err := s.resolveProfile(ctx, claims.UserID, input.Body.ProfileID)
		if err != nil {
			return nil, err
		}

		var state sqlcgen.PlaybackState
		err = s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
			var uErr error
			state, uErr = q.UpsertPlaybackState(ctx, sqlcgen.UpsertPlaybackStateParams{
				ProfileID:  profile.ID,
				MediaID:    input.Body.MediaID,
				PositionMs: input.Body.PositionMs,
				IsWatched:  boolToInt(input.Body.IsWatched),
			})
			return uErr
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("update playback state", err)
		}

		if s.webhooks != nil && input.Body.Event != "" {
			title := ""
			if item, err := s.store.ReadQueries().GetMediaItemByID(ctx, input.Body.MediaID); err == nil {
				title = item.Title
			}
			s.webhooks.Emit(webhook.Event{
				Type:        input.Body.Event,
				MediaID:     input.Body.MediaID,
				MediaTitle:  title,
				ProfileID:   profile.ID,
				ProfileName: profile.Name,
				PositionMs:  input.Body.PositionMs,
			})
		}

		resp := &ProgressResponse{}
		resp.Body.ProfileID = state.ProfileID
		resp.Body.MediaID = state.MediaID
		resp.Body.PositionMs = state.PositionMs
		resp.Body.IsWatched = state.IsWatched != 0
		resp.Body.UpdatedAt = state.UpdatedAt
		return resp, nil
	})

	// Admin: Live Session Monitor
	huma.Register(s.API, huma.Operation{
		OperationID: "listAdminSessions",
		Method:      http.MethodGet,
		Path:        "/api/v1/admin/sessions",
		Summary:     "List active Direct Play & GPU Transcode sessions and /dev/shm usage (Admin)",
		Tags:        []string{"Admin"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *AuthHeader) (*AdminSessionsResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		if claims.Role != "admin" {
			return nil, huma.Error403Forbidden("admin role required")
		}
		sessions := s.trans.ListSessions()
		var directCount, remuxCount, transCount int
		for _, sess := range sessions {
			switch {
			case sess.IsDirectPlay:
				directCount++
			case sess.IsRemux:
				remuxCount++
			default:
				transCount++
			}
		}
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)

		resp := &AdminSessionsResponse{}
		resp.Body.Sessions = sessions
		resp.Body.ShmDir = s.trans.BaseDir()
		resp.Body.ShmUsedBytes = s.trans.BaseDirUsageBytes()
		resp.Body.MemoryAllocMB = float64(mem.Alloc) / (1024 * 1024)
		resp.Body.ActiveDirect = directCount
		resp.Body.ActiveRemux = remuxCount
		resp.Body.ActiveTranscod = transCount
		return resp, nil
	})

	// Admin: Kill Session
	huma.Register(s.API, huma.Operation{
		OperationID: "killAdminSession",
		Method:      http.MethodDelete,
		Path:        "/api/v1/admin/sessions/{session_id}",
		Summary:     "Terminate an active streaming/transcoding session and clean up /dev/shm (Admin)",
		Tags:        []string{"Admin"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *KillSessionInput) (*StatusResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		if claims.Role != "admin" {
			return nil, huma.Error403Forbidden("admin role required")
		}
		if err := s.trans.KillSession(input.SessionID); err != nil {
			if errors.Is(err, transcode.ErrSessionNotFound) {
				return nil, huma.Error404NotFound("session not found")
			}
			return nil, huma.Error500InternalServerError("kill session", err)
		}
		resp := &StatusResponse{}
		resp.Body.Status = "killed"
		return resp, nil
	})

	// Admin: Online SQLite Backup
	huma.Register(s.API, huma.Operation{
		OperationID: "triggerAdminBackup",
		Method:      http.MethodPost,
		Path:        "/api/v1/admin/backup",
		Summary:     "Create an online SQLite WAL snapshot backup (Admin)",
		Tags:        []string{"Admin"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *AuthHeader) (*BackupResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		if claims.Role != "admin" {
			return nil, huma.Error403Forbidden("admin role required")
		}
		dest, err := s.store.Backup(ctx, s.cfg.BackupDir)
		if err != nil {
			return nil, huma.Error500InternalServerError("backup failed", err)
		}
		resp := &BackupResponse{}
		resp.Body.BackupPath = dest
		resp.Body.CreatedAt = time.Now().UTC()
		return resp, nil
	})

	// Admin: Webhooks
	huma.Register(s.API, huma.Operation{
		OperationID: "listWebhooks",
		Method:      http.MethodGet,
		Path:        "/api/v1/admin/webhooks",
		Summary:     "List configured Smart-Home event webhooks (Admin)",
		Tags:        []string{"Admin"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *AuthHeader) (*ListWebhooksResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		if claims.Role != "admin" {
			return nil, huma.Error403Forbidden("admin role required")
		}
		hooks, err := s.store.ReadQueries().ListWebhooks(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("list webhooks", err)
		}
		dtos := make([]WebhookDTO, 0, len(hooks))
		for _, h := range hooks {
			dtos = append(dtos, WebhookDTO{
				ID:      h.ID,
				Name:    h.Name,
				URL:     h.Url,
				Events:  h.Events,
				Enabled: h.Enabled != 0,
			})
		}
		resp := &ListWebhooksResponse{}
		resp.Body.Webhooks = dtos
		return resp, nil
	})

	huma.Register(s.API, huma.Operation{
		OperationID: "createWebhook",
		Method:      http.MethodPost,
		Path:        "/api/v1/admin/webhooks",
		Summary:     "Register a Smart-Home playback webhook (Admin)",
		Tags:        []string{"Admin"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *CreateWebhookInput) (*WebhookSingleResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		if claims.Role != "admin" {
			return nil, huma.Error403Forbidden("admin role required")
		}
		var created sqlcgen.Webhook
		err = s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
			var cErr error
			created, cErr = q.CreateWebhook(ctx, sqlcgen.CreateWebhookParams{
				ID:      uuid.NewString(),
				Name:    input.Body.Name,
				Url:     input.Body.URL,
				Secret:  input.Body.Secret,
				Events:  defaultStr(input.Body.Events, "playback.start,playback.pause,playback.stop"),
				Enabled: 1,
			})
			return cErr
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("create webhook", err)
		}
		return &WebhookSingleResponse{Body: WebhookDTO{
			ID:      created.ID,
			Name:    created.Name,
			URL:     created.Url,
			Events:  created.Events,
			Enabled: created.Enabled != 0,
		}}, nil
	})

	huma.Register(s.API, huma.Operation{
		OperationID: "deleteWebhook",
		Method:      http.MethodDelete,
		Path:        "/api/v1/admin/webhooks/{id}",
		Summary:     "Delete a webhook (Admin)",
		Tags:        []string{"Admin"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *DeleteByIDInput) (*StatusResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		if claims.Role != "admin" {
			return nil, huma.Error403Forbidden("admin role required")
		}
		_ = s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
			return q.DeleteWebhook(ctx, input.ID)
		})
		resp := &StatusResponse{}
		resp.Body.Status = "deleted"
		return resp, nil
	})

	// Admin: Metadata & TMDB Settings
	huma.Register(s.API, huma.Operation{
		OperationID: "getAdminSettings",
		Method:      http.MethodGet,
		Path:        "/api/v1/admin/settings",
		Summary:     "Get server metadata settings (Admin)",
		Tags:        []string{"Admin"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *AuthHeader) (*AdminSettingsResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		if claims.Role != "admin" {
			return nil, huma.Error403Forbidden("admin role required")
		}
		resp := &AdminSettingsResponse{}
		resp.Body.TMDBConfigured = s.scraper != nil && s.scraper.HasAPIKey()
		return resp, nil
	})

	huma.Register(s.API, huma.Operation{
		OperationID: "updateAdminSettings",
		Method:      http.MethodPut,
		Path:        "/api/v1/admin/settings",
		Summary:     "Save TMDB API key in database and refresh missing covers (Admin)",
		Tags:        []string{"Admin"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, input *UpdateAdminSettingsInput) (*AdminSettingsResponse, error) {
		claims, err := s.authenticateContext(ctx, input.Authorization)
		if err != nil {
			return nil, err
		}
		if claims.Role != "admin" {
			return nil, huma.Error403Forbidden("admin role required")
		}
		if err := s.scraper.SetAPIKey(ctx, input.Body.TMDBAPIKey); err != nil {
			return nil, huma.Error500InternalServerError("save settings", err)
		}
		go s.scraper.EnrichMissing(context.Background())
		resp := &AdminSettingsResponse{}
		resp.Body.TMDBConfigured = s.scraper.HasAPIKey()
		return resp, nil
	})
}

func (s *Server) registerStreamingRoutes() {
	// Zero-Copy Fast-Path Direct Play (HTTP 206 Partial Content via stdlib http.ServeContent -> sendfile)
	s.Router.Get("/stream/direct/{media_id}", func(w http.ResponseWriter, r *http.Request) {
		claims, err := s.authenticateRequest(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		mediaID := chi.URLParam(r, "media_id")
		item, err := s.store.ReadQueries().GetMediaItemByID(r.Context(), mediaID)
		if err != nil {
			http.Error(w, "media item not found", http.StatusNotFound)
			return
		}

		if profileID := r.URL.Query().Get("profile_id"); profileID != "" {
			if profile, pErr := s.resolveProfile(r.Context(), claims.UserID, profileID); pErr == nil {
				if item.FskRating > profile.MaxFsk {
					http.Error(w, "forbidden by FSK rating", http.StatusForbidden)
					return
				}
			}
		}

		f, err := os.Open(item.FilePath)
		if err != nil {
			http.Error(w, "media file unavailable", http.StatusNotFound)
			return
		}
		defer f.Close()

		stat, err := f.Stat()
		if err != nil {
			http.Error(w, "stat failed", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", contentTypeForContainer(item.Container))
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		http.ServeContent(w, r, filepath.Base(item.FilePath), stat.ModTime(), f)
	})

	// HLS Master Playlist
	s.Router.Get("/stream/hls/{session_id}/master.m3u8", func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.authenticateRequest(r); err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		sessionID := chi.URLParam(r, "session_id")
		path, err := s.trans.WaitForFile(r.Context(), sessionID, "master.m3u8", 15*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, path)
	})

	// HLS fMP4 Init & Media Segments
	s.Router.Get("/stream/hls/{session_id}/{segment}", func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.authenticateRequest(r); err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		sessionID := chi.URLParam(r, "session_id")
		segment := chi.URLParam(r, "segment")
		path, err := s.trans.WaitForFile(r.Context(), sessionID, segment, 15*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		switch {
		case strings.HasSuffix(segment, ".m3u8"):
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		case strings.HasSuffix(segment, ".mp4"):
			w.Header().Set("Content-Type", "video/mp4")
		case strings.HasSuffix(segment, ".m4s"):
			w.Header().Set("Content-Type", "video/iso.segment")
		}
		http.ServeFile(w, r, path)
	})

	// HLS Session Stop & /dev/shm Cleanup (DELETE + POST /stop for navigator.sendBeacon)
	stopHLSHandler := func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.authenticateRequest(r); err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		sessionID := chi.URLParam(r, "session_id")
		if err := s.trans.KillSession(sessionID); err != nil {
			if errors.Is(err, transcode.ErrSessionNotFound) {
				http.Error(w, "session not found", http.StatusNotFound)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
	s.Router.Delete("/stream/hls/{session_id}", stopHLSHandler)
	s.Router.Post("/stream/hls/{session_id}/stop", stopHLSHandler)

	// External Subtitle Serving (supports on-the-fly .srt -> WebVTT conversion via ?format=vtt for browsers)
	s.Router.Get("/stream/subtitles/{media_id}/{stream_id}", func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.authenticateRequest(r); err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mediaID := chi.URLParam(r, "media_id")
		streamID := chi.URLParam(r, "stream_id")
		st, err := s.store.ReadQueries().GetMediaStreamByID(r.Context(), sqlcgen.GetMediaStreamByIDParams{
			ID:      streamID,
			MediaID: mediaID,
		})
		if err != nil || st.ExternalPath == "" {
			http.Error(w, "subtitle not found", http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("format") == "vtt" && strings.EqualFold(filepath.Ext(st.ExternalPath), ".srt") {
			raw, err := os.ReadFile(st.ExternalPath)
			if err != nil {
				http.Error(w, "subtitle file unavailable", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
			_, _ = w.Write([]byte(convertSRTToWebVTT(string(raw))))
			return
		}
		if strings.EqualFold(filepath.Ext(st.ExternalPath), ".vtt") {
			w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		} else {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		}
		http.ServeFile(w, r, st.ExternalPath)
	})

	// Cached Local WebP Posters, Backdrops & Trickplay Sprites
	s.Router.Get("/api/v1/library/images/{filename}", func(w http.ResponseWriter, r *http.Request) {
		filename := filepath.Base(chi.URLParam(r, "filename"))
		if filename == "." || filename == "/" || strings.Contains(filename, "..") {
			http.Error(w, "invalid filename", http.StatusBadRequest)
			return
		}
		fullPath := filepath.Join(s.cfg.ImageCacheDir, filename)
		w.Header().Set("Cache-Control", "public, max-age=604800")
		http.ServeFile(w, r, fullPath)
	})
}

func (s *Server) issueAuthResponse(ctx context.Context, user sqlcgen.User) (*AuthResponse, error) {
	pair, err := s.authSvc.IssueTokens(user.ID, user.Username, user.Role)
	if err != nil {
		return nil, huma.Error500InternalServerError("issue tokens", err)
	}
	err = s.store.WithWriteLock(func(q *sqlcgen.Queries) error {
		return q.StoreRefreshToken(ctx, sqlcgen.StoreRefreshTokenParams{
			ID:        uuid.NewString(),
			UserID:    user.ID,
			TokenHash: auth.HashToken(pair.RefreshToken),
			ExpiresAt: pair.RefreshExp,
		})
	})
	if err != nil {
		return nil, huma.Error500InternalServerError("store refresh token", err)
	}
	profiles, err := s.store.ReadQueries().ListProfilesByUser(ctx, user.ID)
	if err != nil {
		return nil, huma.Error500InternalServerError("list profiles", err)
	}

	resp := &AuthResponse{}
	resp.Body.AccessToken = pair.AccessToken
	resp.Body.RefreshToken = pair.RefreshToken
	resp.Body.ExpiresAt = pair.ExpiresAt
	resp.Body.User = UserDTO{ID: user.ID, Username: user.Username, Role: user.Role}
	resp.Body.Profiles = mapProfiles(profiles)
	return resp, nil
}

func (s *Server) resolveProfile(ctx context.Context, userID, profileID string) (sqlcgen.Profile, error) {
	if profileID != "" {
		p, err := s.store.ReadQueries().GetProfileByID(ctx, profileID)
		if err != nil {
			return sqlcgen.Profile{}, huma.Error404NotFound("profile not found")
		}
		if p.UserID != userID {
			return sqlcgen.Profile{}, huma.Error403Forbidden("profile belongs to another user")
		}
		return p, nil
	}
	profiles, err := s.store.ReadQueries().ListProfilesByUser(ctx, userID)
	if err != nil || len(profiles) == 0 {
		return sqlcgen.Profile{MaxFsk: 18, PrefAudioLang: "ger", PrefSubLang: "ger", ForceSubEnabled: 1}, nil
	}
	return profiles[0], nil
}

func (s *Server) hydrateMediaItem(ctx context.Context, item sqlcgen.MediaItem, profile sqlcgen.Profile) MediaItemDTO {
	streams, _ := s.store.ReadQueries().ListMediaStreamsByMediaID(ctx, item.ID)
	dto := MediaItemDTO{
		ID:             item.ID,
		Type:           item.Type,
		Title:          item.Title,
		Overview:       item.Overview,
		Year:           item.Year,
		SeriesID:       item.SeriesID.String,
		SeasonNumber:   item.SeasonNumber,
		EpisodeNumber:  item.EpisodeNumber,
		FileSize:       item.FileSize,
		DurationMs:     item.DurationMs,
		BitrateBps:     item.BitrateBps,
		Width:          item.Width,
		Height:         item.Height,
		Container:      item.Container,
		TMDBID:         item.TmdbID,
		FSKRating:      item.FskRating,
		PosterPath:     item.PosterPath,
		BackdropPath:   item.BackdropPath,
		TrickplayPath:  item.TrickplayPath,
		IntroStartMs:   item.IntroStartMs,
		IntroEndMs:     item.IntroEndMs,
		CreditsStartMs: item.CreditsStartMs,
		AddedAt:        item.AddedAt,
		Streams:        mapStreams(streams),
	}
	if profile.ID != "" {
		if ps, err := s.store.ReadQueries().GetPlaybackState(ctx, sqlcgen.GetPlaybackStateParams{
			ProfileID: profile.ID,
			MediaID:   item.ID,
		}); err == nil {
			dto.PositionMs = ps.PositionMs
			dto.IsWatched = ps.IsWatched != 0
		}
	}
	if item.Type == "episode" && item.SeriesID.Valid {
		if nextEp, err := s.store.ReadQueries().GetNextEpisode(ctx, sqlcgen.GetNextEpisodeParams{
			SeriesID:       item.SeriesID,
			SeasonNumber:   item.SeasonNumber,
			EpisodeNumber:  item.EpisodeNumber,
			SeasonNumber_2: item.SeasonNumber,
			FskRating:      profile.MaxFsk,
		}); err == nil {
			dto.NextEpisodeID = nextEp.ID
		}
	}
	return dto
}

func mapProfiles(in []sqlcgen.Profile) []ProfileDTO {
	out := make([]ProfileDTO, 0, len(in))
	for _, p := range in {
		out = append(out, mapProfile(p))
	}
	return out
}

func mapProfile(p sqlcgen.Profile) ProfileDTO {
	return ProfileDTO{
		ID:              p.ID,
		UserID:          p.UserID,
		Name:            p.Name,
		AvatarColor:     p.AvatarColor,
		MaxFSK:          p.MaxFsk,
		PrefAudioLang:   p.PrefAudioLang,
		PrefSubLang:     p.PrefSubLang,
		ForceSubEnabled: p.ForceSubEnabled != 0,
	}
}

func mapStreams(in []sqlcgen.MediaStream) []MediaStreamDTO {
	out := make([]MediaStreamDTO, 0, len(in))
	for _, st := range in {
		out = append(out, MediaStreamDTO{
			ID:           st.ID,
			StreamIndex:  st.StreamIndex,
			StreamType:   st.StreamType,
			Codec:        st.Codec,
			Profile:      st.Profile,
			Language:     st.Language,
			Title:        st.Title,
			BitDepth:     st.BitDepth,
			HDRFormat:    st.HdrFormat,
			Channels:     st.Channels,
			IsForced:     st.IsForced != 0,
			IsDefault:    st.IsDefault != 0,
			ExternalPath: st.ExternalPath,
		})
	}
	return out
}

func contentTypeForContainer(c string) string {
	switch strings.ToLower(c) {
	case "mkv":
		return "video/x-matroska"
	case "mp4", "m4v":
		return "video/mp4"
	case "webm":
		return "video/webm"
	case "mov":
		return "video/quicktime"
	default:
		return "application/octet-stream"
	}
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Range")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Expose-Headers", "Content-Range, Accept-Ranges, Content-Length")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func defaultStr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

var srtTimestampRegex = regexp.MustCompile(`(\d{2}:\d{2}:\d{2}),(\d{3})`)

func convertSRTToWebVTT(srt string) string {
	clean := strings.TrimPrefix(srt, "\uFEFF")
	clean = strings.ReplaceAll(clean, "\r\n", "\n")
	clean = srtTimestampRegex.ReplaceAllString(clean, "$1.$2")
	return "WEBVTT\n\n" + strings.TrimSpace(clean) + "\n"
}
