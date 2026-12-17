package watcher

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestWatcherScanExistingToggleAndFilter(t *testing.T) {
	dir := t.TempDir()
	existingImg := filepath.Join(dir, "existing.png")
	ignoredTxt := filepath.Join(dir, "notes.txt")
	ignoredTmp := filepath.Join(dir, "partial.png.tmp")
	if err := os.WriteFile(existingImg, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ignoredTxt, []byte("txt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ignoredTmp, []byte("tmp"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Case 1: ScanExistingOnStart = false skips existingImg, picks up new.jpg.
	var mu sync.Mutex
	var got []string
	var w *Watcher
	w = New(Options{
		Dir:                 dir,
		PollInterval:        100 * time.Millisecond,
		ScanExistingOnStart: false,
		AllowedExtensions:   []string{".png", ".jpg"},
		OnFile: func(p string) {
			mu.Lock()
			got = append(got, filepath.Base(p))
			mu.Unlock()
			w.MarkDone(p)
		},
	})
	if err := w.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	newImg := filepath.Join(dir, "new.JPG")
	if err := os.WriteFile(newImg, []byte("jpg"), 0o644); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	w.Stop()

	mu.Lock()
	if len(got) != 1 || got[0] != "new.JPG" {
		t.Fatalf("expected only [new.JPG], got %v", got)
	}
	mu.Unlock()

	// Case 2: ScanExistingOnStart = true picks up existingImg immediately.
	got = nil
	var w2 *Watcher
	w2 = New(Options{
		Dir:                 dir,
		PollInterval:        100 * time.Millisecond,
		ScanExistingOnStart: true,
		AllowedExtensions:   []string{".png"},
		OnFile: func(p string) {
			mu.Lock()
			got = append(got, filepath.Base(p))
			mu.Unlock()
			w2.MarkDone(p)
		},
	})
	if err := w2.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	w2.Stop()

	mu.Lock()
	if len(got) != 1 || got[0] != "existing.png" {
		t.Fatalf("expected [existing.png], got %v", got)
	}
	mu.Unlock()
}

func TestWaitStableWaitsForChunkedWrites(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "scan.png")
	f, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}

	doneWriting := make(chan struct{})
	go func() {
		defer close(doneWriting)
		for i := 0; i < 3; i++ {
			_, _ = f.Write([]byte("chunk-data-"))
			_ = f.Sync()
			time.Sleep(30 * time.Millisecond)
		}
		_ = f.Close()
	}()

	err = WaitStable(context.Background(), target, 50*time.Millisecond, 20)
	<-doneWriting
	if err != nil {
		t.Fatalf("WaitStable failed: %v", err)
	}

	info, err := os.Stat(target)
	if err != nil || info.Size() != 33 {
		t.Fatalf("expected stabilized size 33, got %v (err=%v)", info, err)
	}
}
