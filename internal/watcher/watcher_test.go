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
	w := New(Options{
		Dir:                 dir,
		PollInterval:        100 * time.Millisecond,
		ScanExistingOnStart: false,
		AllowedExtensions:   []string{".png", ".jpg"},
		OnFile: func(p string, done func()) {
			mu.Lock()
			got = append(got, filepath.Base(p))
			mu.Unlock()
			done()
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
	w2 := New(Options{
		Dir:                 dir,
		PollInterval:        100 * time.Millisecond,
		ScanExistingOnStart: true,
		AllowedExtensions:   []string{".png"},
		OnFile: func(p string, done func()) {
			mu.Lock()
			got = append(got, filepath.Base(p))
			mu.Unlock()
			done()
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

func TestWatcherDoneCallbackIdempotentAndReleasesInFlight(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "doc.png")
	if err := os.WriteFile(imgPath, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var doneFuncs []func()
	w := New(Options{
		Dir:               dir,
		AllowedExtensions: []string{".png"},
		OnFile: func(p string, done func()) {
			mu.Lock()
			doneFuncs = append(doneFuncs, done)
			mu.Unlock()
		},
	})

	ctx := context.Background()
	w.scanOnce(ctx)
	w.scanOnce(ctx) // Must not re-dispatch while inFlight.

	mu.Lock()
	if len(doneFuncs) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 dispatch while inFlight, got %d", len(doneFuncs))
	}
	firstDone := doneFuncs[0]
	mu.Unlock()

	// Remove and finish first dispatch; verify inFlight and seen are cleared.
	if err := os.Remove(imgPath); err != nil {
		t.Fatal(err)
	}
	firstDone()
	w.mu.Lock()
	if len(w.inFlight) != 0 || len(w.seen) != 0 {
		w.mu.Unlock()
		t.Fatalf("expected inFlight and seen empty after firstDone, got inFlight=%d seen=%d", len(w.inFlight), len(w.seen))
	}
	w.mu.Unlock()

	// Recreate file and trigger second dispatch; calling firstDone again must be a no-op.
	if err := os.WriteFile(imgPath, []byte("png2"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.scanOnce(ctx)
	mu.Lock()
	if len(doneFuncs) != 2 {
		mu.Unlock()
		t.Fatalf("expected 2nd dispatch after firstDone released path, got %d", len(doneFuncs))
	}
	secondDone := doneFuncs[1]
	mu.Unlock()

	firstDone()
	firstDone()
	w.mu.Lock()
	if _, busy := w.inFlight[imgPath]; !busy {
		w.mu.Unlock()
		t.Fatal("stale firstDone call must not release second dispatch from inFlight")
	}
	w.mu.Unlock()

	secondDone()
	secondDone()
	w.mu.Lock()
	if len(w.inFlight) != 0 {
		w.mu.Unlock()
		t.Fatalf("expected inFlight empty after secondDone, got %d", len(w.inFlight))
	}
	w.mu.Unlock()

	// Nil OnFile and canceled context must not leave paths stuck in inFlight.
	wNil := New(Options{Dir: dir, AllowedExtensions: []string{".png"}})
	wNil.scanOnce(ctx)
	wNil.mu.Lock()
	if len(wNil.inFlight) != 0 {
		wNil.mu.Unlock()
		t.Fatalf("expected inFlight empty when OnFile is nil, got %d", len(wNil.inFlight))
	}
	wNil.mu.Unlock()

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	wCancel := New(Options{
		Dir:               dir,
		AllowedExtensions: []string{".png"},
		OnFile:            func(string, func()) {},
	})
	wCancel.scanOnce(canceledCtx)
	wCancel.mu.Lock()
	if len(wCancel.inFlight) != 0 {
		wCancel.mu.Unlock()
		t.Fatalf("expected inFlight empty when ctx is canceled, got %d", len(wCancel.inFlight))
	}
	wCancel.mu.Unlock()
}
