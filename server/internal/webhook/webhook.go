package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/TheRudin/Kalenda/server/internal/db"
)

// Event represents a Kalenda playback lifecycle webhook payload for Smart-Home integrations.
type Event struct {
	Type        string    `json:"event"` // playback.start | playback.pause | playback.stop
	Timestamp   time.Time `json:"timestamp"`
	MediaID     string    `json:"media_id"`
	MediaTitle  string    `json:"media_title"`
	ProfileID   string    `json:"profile_id"`
	ProfileName string    `json:"profile_name"`
	PositionMs  int64     `json:"position_ms"`
}

// Dispatcher asynchronously fans out webhook events to configured endpoints.
type Dispatcher struct {
	store  *db.Store
	client *http.Client
	logger *slog.Logger
}

// NewDispatcher creates a webhook dispatcher.
func NewDispatcher(store *db.Store, logger *slog.Logger) *Dispatcher {
	if logger == nil {
		logger = slog.Default()
	}
	return &Dispatcher{
		store:  store,
		client: &http.Client{Timeout: 5 * time.Second},
		logger: logger,
	}
}

// Emit delivers an event asynchronously to all enabled matching webhooks.
func (d *Dispatcher) Emit(evt Event) {
	if evt.Timestamp.IsZero() {
		evt.Timestamp = time.Now().UTC()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()

		hooks, err := d.store.ReadQueries().ListEnabledWebhooks(ctx)
		if err != nil {
			return
		}
		body, err := json.Marshal(evt)
		if err != nil {
			return
		}

		for _, h := range hooks {
			if !matchesEvent(h.Events, evt.Type) {
				continue
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.Url, bytes.NewReader(body))
			if err != nil {
				continue
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Kalenda-Event", evt.Type)
			if h.Secret != "" {
				mac := hmac.New(sha256.New, []byte(h.Secret))
				mac.Write(body)
				req.Header.Set("X-Kalenda-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
			}
			resp, err := d.client.Do(req)
			if err != nil {
				d.logger.Warn("webhook delivery failed", "webhook", h.Name, "err", err)
				continue
			}
			_ = resp.Body.Close()
		}
	}()
}

func matchesEvent(csv, eventType string) bool {
	for _, part := range strings.Split(csv, ",") {
		if strings.TrimSpace(part) == eventType || strings.TrimSpace(part) == "*" {
			return true
		}
	}
	return false
}
