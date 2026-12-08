package transcode

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/TheRudin/Kalenda/server/internal/decision"
	"github.com/google/uuid"
)

var ErrSessionNotFound = errors.New("transcode session not found")

// SessionInfo is returned to the Admin Live-Session-Monitor.
type SessionInfo struct {
	SessionID     string                `json:"session_id"`
	MediaID       string                `json:"media_id"`
	MediaTitle    string                `json:"media_title"`
	Username      string                `json:"username"`
	ProfileName   string                `json:"profile_name"`
	Client        string                `json:"client"`
	Mode          decision.PlaybackMode `json:"mode"`
	HWAccel       HWAccelMode           `json:"hw_accel"`
	BitrateBps    int64                 `json:"bitrate_bps"`
	FPS           float64               `json:"fps"`
	StartedAt     time.Time             `json:"started_at"`
	LastAccessAt  time.Time             `json:"last_access_at"`
	WorkDirBytes  int64                 `json:"work_dir_bytes"`
	IsDirectPlay  bool                  `json:"is_direct_play"`
}

type managedSession struct {
	info    SessionInfo
	workDir string
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	done    chan struct{}
	mu      sync.Mutex
}

// Manager orchestrates active HLS transcode sessions and direct-play session tracking.
type Manager struct {
	baseDir     string
	hwAccel     HWAccelMode
	vaapiDevice string
	idleTimeout time.Duration
	logger      *slog.Logger

	mu       sync.RWMutex
	sessions map[string]*managedSession
	stopCh   chan struct{}
}

// NewManager creates an HLS session manager backed by baseDir (e.g. /dev/shm/kalenda).
func NewManager(baseDir string, hwAccel HWAccelMode, vaapiDevice string, idleTimeout time.Duration, logger *slog.Logger) *Manager {
	if idleTimeout <= 0 {
		idleTimeout = 30 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	_ = os.MkdirAll(baseDir, 0o755)
	m := &Manager{
		baseDir:     baseDir,
		hwAccel:     hwAccel,
		vaapiDevice: vaapiDevice,
		idleTimeout: idleTimeout,
		logger:      logger,
		sessions:    make(map[string]*managedSession),
		stopCh:      make(chan struct{}),
	}
	go m.reaperLoop()
	return m
}

// StartSessionRequest describes inputs to launch an HLS transcoding/remuxing session.
type StartSessionRequest struct {
	MediaID          string
	MediaTitle       string
	InputPath        string
	Username         string
	ProfileName      string
	Client           string
	Decision         decision.Result
	StartSeconds     float64
	AudioStreamIndex int
	HWAccelOverride  HWAccelMode
}

// StartHLSSession spawns an isolated FFmpeg subprocess writing fMP4 HLS chunks into a session folder.
func (m *Manager) StartHLSSession(req StartSessionRequest) (SessionInfo, error) {
	sessionID := uuid.NewString()
	workDir := filepath.Join(m.baseDir, sessionID)
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return SessionInfo{}, fmt.Errorf("create session dir: %w", err)
	}

	accel := m.hwAccel
	if req.HWAccelOverride != "" {
		accel = req.HWAccelOverride
	}

	spec := CommandSpec{
		InputPath:        req.InputPath,
		OutputDir:        workDir,
		HWAccel:          accel,
		VAAPIDevice:      m.vaapiDevice,
		Decision:         req.Decision,
		StartSeconds:     req.StartSeconds,
		AudioStreamIndex: req.AudioStreamIndex,
		SegmentSeconds:   4,
	}

	args := BuildFFmpegArgs(spec)
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)

	if err := cmd.Start(); err != nil {
		cancel()
		_ = os.RemoveAll(workDir)
		return SessionInfo{}, fmt.Errorf("start ffmpeg: %w", err)
	}

	now := time.Now().UTC()
	info := SessionInfo{
		SessionID:    sessionID,
		MediaID:      req.MediaID,
		MediaTitle:   req.MediaTitle,
		Username:     req.Username,
		ProfileName:  req.ProfileName,
		Client:       req.Client,
		Mode:         req.Decision.Mode,
		HWAccel:      accel,
		BitrateBps:   req.Decision.TargetBitrateBps,
		FPS:          24.0,
		StartedAt:    now,
		LastAccessAt: now,
		IsDirectPlay: false,
	}

	ms := &managedSession{
		info:    info,
		workDir: workDir,
		cmd:     cmd,
		cancel:  cancel,
		done:    make(chan struct{}),
	}

	m.mu.Lock()
	m.sessions[sessionID] = ms
	m.mu.Unlock()

	go func() {
		defer close(ms.done)
		if err := cmd.Wait(); err != nil && ctx.Err() == nil {
			m.logger.Warn("ffmpeg exited with error", "session_id", sessionID, "err", err)
		}
	}()

	return info, nil
}

// RegisterDirectPlay records an active Direct-Play stream for visibility in the Admin Live-Session-Monitor.
func (m *Manager) RegisterDirectPlay(mediaID, mediaTitle, username, profileName, client string, bitrateBps int64) string {
	sessionID := "dp-" + uuid.NewString()
	now := time.Now().UTC()
	ms := &managedSession{
		info: SessionInfo{
			SessionID:    sessionID,
			MediaID:      mediaID,
			MediaTitle:   mediaTitle,
			Username:     username,
			ProfileName:  profileName,
			Client:       client,
			Mode:         decision.ModeDirectPlay,
			HWAccel:      "",
			BitrateBps:   bitrateBps,
			FPS:          24.0,
			StartedAt:    now,
			LastAccessAt: now,
			IsDirectPlay: true,
		},
	}
	m.mu.Lock()
	m.sessions[sessionID] = ms
	m.mu.Unlock()
	return sessionID
}

// WaitForFile blocks briefly until FFmpeg produces the requested HLS artifact (master.m3u8, init.mp4, seg_xxxx.m4s).
func (m *Manager) WaitForFile(ctx context.Context, sessionID, filename string, timeout time.Duration) (string, error) {
	if strings.Contains(filename, "/") || strings.Contains(filename, "\\") || strings.Contains(filename, "..") {
		return "", fmt.Errorf("invalid segment filename")
	}

	m.mu.RLock()
	ms, ok := m.sessions[sessionID]
	m.mu.RUnlock()
	if !ok || ms.workDir == "" {
		return "", ErrSessionNotFound
	}

	ms.mu.Lock()
	ms.info.LastAccessAt = time.Now().UTC()
	ms.mu.Unlock()

	fullPath := filepath.Join(ms.workDir, filename)
	deadline := time.Now().Add(timeout)
	for {
		if st, err := os.Stat(fullPath); err == nil && st.Size() > 0 {
			return fullPath, nil
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("timed out waiting for %s", filename)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(80 * time.Millisecond):
		}
	}
}

// KillSession terminates the FFmpeg process cleanly (no zombie processes) and deletes the session directory.
func (m *Manager) KillSession(sessionID string) error {
	m.mu.Lock()
	ms, ok := m.sessions[sessionID]
	if ok {
		delete(m.sessions, sessionID)
	}
	m.mu.Unlock()

	if !ok {
		return ErrSessionNotFound
	}

	if ms.cancel != nil {
		ms.cancel()
	}
	if ms.cmd != nil && ms.cmd.Process != nil {
		_ = ms.cmd.Process.Kill()
	}
	if ms.done != nil {
		select {
		case <-ms.done:
		case <-time.After(3 * time.Second):
		}
	}
	if ms.workDir != "" {
		if err := os.RemoveAll(ms.workDir); err != nil {
			return fmt.Errorf("remove session dir: %w", err)
		}
	}
	return nil
}

// ListSessions returns snapshots of all currently active sessions.
func (m *Manager) ListSessions() []SessionInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]SessionInfo, 0, len(m.sessions))
	for _, ms := range m.sessions {
		ms.mu.Lock()
		cp := ms.info
		if ms.workDir != "" {
			cp.WorkDirBytes = dirSize(ms.workDir)
		}
		ms.mu.Unlock()
		out = append(out, cp)
	}
	return out
}

// WorkDir returns the session's working directory if active.
func (m *Manager) WorkDir(sessionID string) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ms, ok := m.sessions[sessionID]
	if !ok {
		return "", false
	}
	return ms.workDir, true
}

// BaseDirUsageBytes returns total disk/RAM-disk bytes used under baseDir (/dev/shm/kalenda).
func (m *Manager) BaseDirUsageBytes() int64 {
	return dirSize(m.baseDir)
}

// BaseDir returns the configured transcode scratch root.
func (m *Manager) BaseDir() string {
	return m.baseDir
}

// Close shuts down the reaper and kills all running FFmpeg sessions.
func (m *Manager) Close() {
	close(m.stopCh)
	m.mu.RLock()
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	m.mu.RUnlock()
	for _, id := range ids {
		_ = m.KillSession(id)
	}
}

func (m *Manager) reaperLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			now := time.Now().UTC()
			var stale []string
			m.mu.RLock()
			for id, ms := range m.sessions {
				ms.mu.Lock()
				if now.Sub(ms.info.LastAccessAt) > m.idleTimeout {
					stale = append(stale, id)
				}
				ms.mu.Unlock()
			}
			m.mu.RUnlock()
			for _, id := range stale {
				m.logger.Info("cleaning up inactive session", "session_id", id)
				_ = m.KillSession(id)
			}
		}
	}
}

func dirSize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}
