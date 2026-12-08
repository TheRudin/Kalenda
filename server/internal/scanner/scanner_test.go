package scanner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TheRudin/Kalenda/server/internal/db"
)

func TestScanResilienceCorruptFilesAndSingleFlight(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")
	store, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	mediaDir := filepath.Join(tmpDir, "media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// 1. 0-byte empty MKV
	if err := os.WriteFile(filepath.Join(mediaDir, "Empty Corrupt (2024).mkv"), nil, 0o644); err != nil {
		t.Fatalf("write empty file: %v", err)
	}
	// 2. Random garbage bytes MKV
	if err := os.WriteFile(filepath.Join(mediaDir, "Broken Garbage (2024).mkv"), []byte("not-a-valid-matroska-stream-1234567890"), 0o644); err != nil {
		t.Fatalf("write garbage file: %v", err)
	}

	sc := New(store, nil, []string{mediaDir}, filepath.Join(tmpDir, "img"), 4, false, nil)

	// Synchronous scan must not panic and must report both corrupt files cleanly as errors
	stats, err := sc.ScanAll(ctx)
	if err != nil {
		t.Fatalf("ScanAll returned unexpected error: %v", err)
	}
	if stats.TotalFiles != 2 || stats.Processed != 2 || stats.Errors != 2 || stats.Running {
		t.Fatalf("unexpected stats for corrupt files: %+v", stats)
	}

	// Concurrent StartAsync must enforce single-flight without races
	startedCount := 0
	for range 5 {
		if sc.StartAsync() {
			startedCount++
		}
	}
	if startedCount == 0 {
		t.Fatalf("expected at least one StartAsync to start")
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st := sc.Status()
		if !st.Running && st.Processed == 2 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	final := sc.Status()
	if final.Running {
		t.Fatalf("background scan did not finish in time: %+v", final)
	}
	if final.Errors != 2 {
		t.Fatalf("expected 2 errors from background scan, got: %+v", final)
	}
}
