package transcode

import (
	"bytes"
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
	SessionID    string                `json:"session_id"`
	MediaID      string                `json:"media_id"`
	MediaTitle   string                `json:"media_title"`
	Username     string                `json:"username"`
	ProfileName  string                `json:"profile_name"`
	Client       string                `json:"client"`
	Mode         decision.PlaybackMode `json:"mode"`
	HWAccel      HWAccelMode           `json:"hw_accel"`
	BitrateBps   int64                 `json:"bitrate_bps"`
	FPS          float64               `json:"fps"`
	StartedAt    time.Time             `json:"started_at"`
	LastAccessAt time.Time             `json:"last_access_at"`
	WorkDirBytes int64                 `json:"work_dir_bytes"`
	IsDirectPlay bool                  `json:"is_direct_play"`
	IsRemux      bool                  `json:"is_remux"`
}

type managedSession struct {
	info        SessionInfo
	req         StartSessionRequest
	workDir     string
	cmd         *exec.Cmd
	cancel      context.CancelFunc
	done        chan struct{}
	failedEarly bool
	retriedSW   bool
	mu          sync.Mutex
}

// Manager orchestrates active HLS transcode sessions and direct-play session tracking.
type Manager struct {
	baseDir         string
	hwAccel         HWAccelMode
	vaapiDevice     string
	hasLibplacebo   bool
	hasTonemapVAAPI bool
	maxCPUThreads   int
	idleTimeout     time.Duration
	logger          *slog.Logger

	mu       sync.RWMutex
	sessions map[string]*managedSession
	stopCh   chan struct{}
}

// NewManager creates an HLS session manager backed by baseDir (e.g. /dev/shm/kalenda)
// and probes GPU hardware encoding & tone-mapping filter capabilities at startup.
func NewManager(baseDir string, hwAccel HWAccelMode, vaapiDevice string, idleTimeout time.Duration, logger *slog.Logger) *Manager {
	if idleTimeout <= 0 {
		idleTimeout = 30 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	if vaapiDevice == "" {
		vaapiDevice = "/dev/dri/renderD128"
	}
	_ = os.MkdirAll(baseDir, 0o755)

	effectiveAccel := detectEffectiveHWAccel(hwAccel, vaapiDevice, logger)
	hasPlacebo, hasTonemapVA := detectFFmpegFilters(logger)

	m := &Manager{
		baseDir:         baseDir,
		hwAccel:         effectiveAccel,
		vaapiDevice:     vaapiDevice,
		hasLibplacebo:   hasPlacebo,
		hasTonemapVAAPI: hasTonemapVA,
		maxCPUThreads:   4, // Strict CPU cap on software fallback so Docker never runs away with 100% CPU
		idleTimeout:     idleTimeout,
		logger:          logger,
		sessions:        make(map[string]*managedSession),
		stopCh:          make(chan struct{}),
	}
	go m.reaperLoop()
	return m
}

func detectFFmpegFilters(logger *slog.Logger) (hasLibplacebo, hasTonemapVAAPI bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-filters").Output()
	if err != nil {
		return false, false
	}
	text := string(out)
	hasLibplacebo = strings.Contains(text, " libplacebo ")
	hasTonemapVAAPI = strings.Contains(text, " tonemap_vaapi ")
	logger.Info("ffmpeg tone-mapping filters probed", "libplacebo", hasLibplacebo, "tonemap_vaapi", hasTonemapVAAPI)
	return hasLibplacebo, hasTonemapVAAPI
}

// detectEffectiveHWAccel runs a fast 1-frame FFmpeg probe to verify the configured GPU pipeline actually works.
func detectEffectiveHWAccel(requested HWAccelMode, vaapiDevice string, logger *slog.Logger) HWAccelMode {
	if requested == "" || requested == HWAccelSoftware {
		return HWAccelSoftware
	}
	if requested == HWAccelVAAPI || requested == HWAccelQSV {
		if _, err := os.Stat(vaapiDevice); err != nil {
			logger.Warn("GPU device unavailable, falling back to software libx264 transcoding",
				"requested", requested, "device", vaapiDevice, "err", err)
			return HWAccelSoftware
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	var testArgs []string
	switch requested {
	case HWAccelQSV:
		testArgs = []string{"-hide_banner", "-loglevel", "error", "-init_hw_device", "qsv=hw", "-f", "lavfi", "-i", "color=c=black:s=64x64:d=0.1", "-frames:v", "1", "-c:v", "h264_qsv", "-f", "null", "-"}
	case HWAccelVulkan:
		testArgs = []string{"-hide_banner", "-loglevel", "error", "-init_hw_device", "vulkan=vk:0", "-f", "lavfi", "-i", "color=c=black:s=64x64:d=0.1", "-frames:v", "1", "-f", "null", "-"}
	default:
		testArgs = []string{"-hide_banner", "-loglevel", "error", "-vaapi_device", vaapiDevice, "-f", "lavfi", "-i", "color=c=black:s=64x64:d=0.1", "-vf", "format=nv12,hwupload", "-frames:v", "1", "-c:v", "h264_vaapi", "-f", "null", "-"}
	}

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "ffmpeg", testArgs...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		logger.Warn("GPU hardware encode self-test failed, automatically using software libx264 fallback",
			"requested", requested, "device", vaapiDevice, "stderr", strings.TrimSpace(stderr.String()))
		return HWAccelSoftware
	}

	logger.Info("GPU hardware transcoding verified", "hw_accel", requested, "device", vaapiDevice)
	return requested
}

// EffectiveHWAccel returns the active hardware acceleration mode after startup probing.
func (m *Manager) EffectiveHWAccel() HWAccelMode {
	return m.hwAccel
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
// Any previous HLS session for the same user+client is cleanly terminated first to prevent stacked FFmpeg CPU spikes.
func (m *Manager) StartHLSSession(req StartSessionRequest) (SessionInfo, error) {
	if req.Username != "" && req.Client != "" {
		m.killExistingForUserClient(req.Username, req.Client)
	}

	sessionID := uuid.NewString()
	workDir := filepath.Join(m.baseDir, sessionID)
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return SessionInfo{}, fmt.Errorf("create session dir: %w", err)
	}

	accel := m.hwAccel
	if req.HWAccelOverride != "" {
		accel = req.HWAccelOverride
	}

	now := time.Now().UTC()
	isRemux := req.Decision.VideoCopy && req.Decision.AudioCopy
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
		IsRemux:      isRemux,
	}

	ms := &managedSession{
		info:    info,
		req:     req,
		workDir: workDir,
	}

	if err := m.launchFFmpeg(ms, accel); err != nil {
		_ = os.RemoveAll(workDir)
		return SessionInfo{}, err
	}

	m.mu.Lock()
	m.sessions[sessionID] = ms
	m.mu.Unlock()

	return info, nil
}

func (m *Manager) killExistingForUserClient(username, client string) {
	m.mu.RLock()
	var oldIDs []string
	for id, ms := range m.sessions {
		ms.mu.Lock()
		if !ms.info.IsDirectPlay && ms.info.Username == username && ms.info.Client == client {
			oldIDs = append(oldIDs, id)
		}
		ms.mu.Unlock()
	}
	m.mu.RUnlock()
	for _, id := range oldIDs {
		_ = m.KillSession(id)
	}
}

func (m *Manager) launchFFmpeg(ms *managedSession, accel HWAccelMode) error {
	spec := CommandSpec{
		InputPath:        ms.req.InputPath,
		OutputDir:        ms.workDir,
		HWAccel:          accel,
		VAAPIDevice:      m.vaapiDevice,
		Decision:         ms.req.Decision,
		StartSeconds:     ms.req.StartSeconds,
		AudioStreamIndex: ms.req.AudioStreamIndex,
		SegmentSeconds:   4,
		HasLibplacebo:    m.hasLibplacebo,
		HasTonemapVAAPI:  m.hasTonemapVAAPI,
		MaxCPUThreads:    m.maxCPUThreads,
	}

	args := BuildFFmpegArgs(spec)
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		cancel()
		return fmt.Errorf("start ffmpeg: %w", err)
	}

	done := make(chan struct{})
	ms.mu.Lock()
	ms.cmd = cmd
	ms.cancel = cancel
	ms.done = done
	ms.failedEarly = false
	ms.info.HWAccel = accel
	ms.mu.Unlock()

	go func() {
		defer close(done)
		if err := cmd.Wait(); err != nil && ctx.Err() == nil {
			errTail := strings.TrimSpace(stderrBuf.String())
			if len(errTail) > 500 {
				errTail = errTail[len(errTail)-500:]
			}
			m.logger.Warn("ffmpeg exited with error",
				"session_id", ms.info.SessionID,
				"hw_accel", accel,
				"err", err,
				"stderr", errTail,
			)
			ms.mu.Lock()
			ms.failedEarly = true
			ms.mu.Unlock()
		}
	}()

	return nil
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
			IsRemux:      false,
		},
	}
	m.mu.Lock()
	m.sessions[sessionID] = ms
	m.mu.Unlock()
	return sessionID
}

// WaitForFile blocks briefly until FFmpeg produces the requested HLS artifact (master.m3u8, init.mp4, seg_xxxx.m4s).
// If GPU transcoding fails early before producing master.m3u8, it automatically retries once with software libx264.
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

		// Automatic runtime fallback from GPU to software libx264 if FFmpeg failed early
		ms.mu.Lock()
		shouldRetrySW := ms.failedEarly && !ms.retriedSW && ms.info.HWAccel != HWAccelSoftware && !ms.req.Decision.VideoCopy
		if shouldRetrySW {
			ms.retriedSW = true
		}
		failedTerminal := ms.failedEarly && !shouldRetrySW
		ms.mu.Unlock()

		if shouldRetrySW {
			m.logger.Warn("retrying failed GPU transcode session with software libx264", "session_id", sessionID)
			if err := m.launchFFmpeg(ms, HWAccelSoftware); err != nil {
				return "", fmt.Errorf("software fallback failed: %w", err)
			}
			continue
		}
		if failedTerminal {
			return "", fmt.Errorf("transcode process exited before producing %s", filename)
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

	ms.mu.Lock()
	cancel := ms.cancel
	cmd := ms.cmd
	done := ms.done
	workDir := ms.workDir
	ms.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
	if workDir != "" {
		if err := os.RemoveAll(workDir); err != nil {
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
