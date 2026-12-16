package logging

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoggerFilesTraceAndRingBuffer(t *testing.T) {
	dir := t.TempDir()
	var stdout bytes.Buffer

	mgr, err := NewManager(Options{
		Dir:       dir,
		Level:     "debug",
		MaxSizeMB: 1,
		Stdout:    &stdout,
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}
	defer mgr.Close()

	tid := NewTraceID()
	if len(tid) != 16 {
		t.Fatalf("expected 16-char trace id, got %q", tid)
	}

	log := WithTrace(mgr.Logger, tid)
	log.Info("scan started", slog.String("file", "demo.png"))
	log.Error("upload failed", slog.Int("status", 500))

	if err := mgr.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	infoBytes, err := os.ReadFile(filepath.Join(dir, "micros-scan-info.log"))
	if err != nil {
		t.Fatalf("read info log: %v", err)
	}
	errBytes, err := os.ReadFile(filepath.Join(dir, "micros-scan-error.log"))
	if err != nil {
		t.Fatalf("read error log: %v", err)
	}

	infoText := string(infoBytes)
	errText := string(errBytes)

	if !strings.Contains(infoText, "[TID:"+tid+"]") || !strings.Contains(infoText, "scan started") {
		t.Fatalf("info log missing expected content: %s", infoText)
	}
	if strings.Contains(errText, "scan started") {
		t.Fatalf("error log should not contain INFO entries: %s", errText)
	}
	if !strings.Contains(errText, "upload failed") || !strings.Contains(errText, "status=500") {
		t.Fatalf("error log missing ERROR entry: %s", errText)
	}

	all := mgr.Ring.Snapshot(slog.LevelDebug, "", true)
	if len(all) != 2 || all[0].Message != "upload failed" {
		t.Fatalf("unexpected ring buffer entries: %+v", all)
	}
	filtered := mgr.Ring.Snapshot(slog.LevelInfo, "demo.png", false)
	if len(filtered) != 1 || filtered[0].TraceID != tid {
		t.Fatalf("unexpected filtered entries: %+v", filtered)
	}
}

func TestRollingFileSizeRotation(t *testing.T) {
	dir := t.TempDir()
	rf, err := newRollingFile(dir, "micros-scan-info", 64, 30)
	if err != nil {
		t.Fatalf("newRollingFile failed: %v", err)
	}
	defer rf.Close()

	now := time.Now()
	line := strings.Repeat("a", 40) + "\n"
	if err := rf.WriteLine(now, line); err != nil {
		t.Fatal(err)
	}
	if err := rf.WriteLine(now, line); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var rotated int
	for _, e := range entries {
		if strings.Contains(e.Name(), "_micros-scan-info_") {
			rotated++
		}
	}
	if rotated < 1 {
		t.Fatalf("expected at least 1 rotated log file, got %d", rotated)
	}
}

func TestRingBufferCapacity(t *testing.T) {
	rb := NewRingBuffer(3)
	for i := 0; i < 5; i++ {
		rb.Append(Entry{Message: string(rune('a' + i))})
	}
	got := rb.Snapshot(slog.LevelDebug, "", false)
	if len(got) != 3 || got[0].Message != "c" || got[2].Message != "e" {
		t.Fatalf("unexpected ring snapshot: %+v", got)
	}
}
