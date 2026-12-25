package watcher

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var ignoredTempSuffixes = []string{".tmp", ".part", ".crdownload", ".downloading"}

// Options configures directory polling behavior.
type Options struct {
	Dir                 string
	PollInterval        time.Duration
	ScanExistingOnStart bool
	AllowedExtensions   []string
	Logger              *slog.Logger
	OnFile              func(path string, done func())
}

// Watcher polls a directory at a fixed interval and notifies OnFile for new image files.
type Watcher struct {
	opts       Options
	allowedExt map[string]struct{}

	mu       sync.Mutex
	inFlight map[string]struct{}
	seen     map[string]struct{}
	stopOnce sync.Once
	cancel   context.CancelFunc
	done     chan struct{}
}

// New creates a Watcher configured with opts.
func New(opts Options) *Watcher {
	if opts.PollInterval < 100*time.Millisecond {
		opts.PollInterval = 100 * time.Millisecond
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	allowed := normalizeAllowedExtensions(opts.AllowedExtensions)
	return &Watcher{
		opts:       opts,
		allowedExt: allowed,
		inFlight:   make(map[string]struct{}),
		seen:       make(map[string]struct{}),
		done:       make(chan struct{}),
	}
}

// Start begins polling in a background goroutine until ctx is canceled or Stop is called.
func (w *Watcher) Start(ctx context.Context) error {
	if strings.TrimSpace(w.opts.Dir) == "" {
		return errors.New("watch dir is empty")
	}
	if err := os.MkdirAll(w.opts.Dir, 0o755); err != nil {
		return fmt.Errorf("create watch dir %s: %w", w.opts.Dir, err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	w.mu.Lock()
	w.cancel = cancel
	w.mu.Unlock()

	if !w.opts.ScanExistingOnStart {
		w.recordBaseline()
	}

	go w.loop(runCtx, w.opts.ScanExistingOnStart)
	return nil
}

// Stop halts polling and waits for the polling goroutine to exit.
func (w *Watcher) Stop() {
	w.stopOnce.Do(func() {
		w.mu.Lock()
		cancel := w.cancel
		w.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		<-w.done
	})
}

// MarkDone clears the in-flight marker after a worker finishes processing path.
func (w *Watcher) MarkDone(path string) {
	w.mu.Lock()
	delete(w.inFlight, path)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		delete(w.seen, path)
	}
	w.mu.Unlock()
}

func (w *Watcher) loop(ctx context.Context, scanImmediately bool) {
	defer close(w.done)
	if scanImmediately {
		w.scanOnce(ctx)
	}
	ticker := time.NewTicker(w.opts.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.scanOnce(ctx)
		}
	}
}

func (w *Watcher) recordBaseline() {
	entries, err := os.ReadDir(w.opts.Dir)
	if err != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, entry := range entries {
		if w.matchEntry(entry) {
			w.seen[filepath.Join(w.opts.Dir, entry.Name())] = struct{}{}
		}
	}
}

func (w *Watcher) scanOnce(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	entries, err := os.ReadDir(w.opts.Dir)
	if err != nil {
		w.opts.Logger.Warn("读取监听目录失败", slog.String("dir", w.opts.Dir), slog.Any("error", err))
		return
	}

	present := make(map[string]struct{}, len(entries))
	var toDispatch []string

	w.mu.Lock()
	for _, entry := range entries {
		if !w.matchEntry(entry) {
			continue
		}
		fullPath := filepath.Join(w.opts.Dir, entry.Name())
		present[fullPath] = struct{}{}

		if _, busy := w.inFlight[fullPath]; busy {
			continue
		}
		if _, alreadySeen := w.seen[fullPath]; alreadySeen {
			continue
		}
		w.inFlight[fullPath] = struct{}{}
		w.seen[fullPath] = struct{}{}
		toDispatch = append(toDispatch, fullPath)
	}
	for p := range w.seen {
		if _, ok := present[p]; !ok {
			if _, busy := w.inFlight[p]; !busy {
				delete(w.seen, p)
			}
		}
	}
	w.mu.Unlock()

	for i, p := range toDispatch {
		if ctx.Err() != nil {
			for _, rem := range toDispatch[i:] {
				w.MarkDone(rem)
			}
			return
		}
		var once sync.Once
		path := p
		done := func() { once.Do(func() { w.MarkDone(path) }) }
		if w.opts.OnFile != nil {
			w.opts.OnFile(path, done)
		} else {
			done()
		}
	}
}

func (w *Watcher) matchEntry(entry os.DirEntry) bool {
	return matchDirEntry(entry, w.allowedExt)
}

func normalizeAllowedExtensions(exts []string) map[string]struct{} {
	allowed := make(map[string]struct{}, len(exts))
	for _, ext := range exts {
		norm := strings.ToLower(strings.TrimSpace(ext))
		if norm == "" {
			continue
		}
		if !strings.HasPrefix(norm, ".") {
			norm = "." + norm
		}
		allowed[norm] = struct{}{}
	}
	return allowed
}

func matchDirEntry(entry os.DirEntry, allowedExt map[string]struct{}) bool {
	if entry.IsDir() {
		return false
	}
	name := entry.Name()
	if name == "" || strings.HasPrefix(name, ".") {
		return false
	}
	lower := strings.ToLower(name)
	for _, suf := range ignoredTempSuffixes {
		if strings.HasSuffix(lower, suf) {
			return false
		}
	}
	if len(allowedExt) == 0 {
		return true
	}
	ext := strings.ToLower(filepath.Ext(name))
	_, ok := allowedExt[ext]
	return ok
}

// CountMatchingFiles returns the number of regular files in dir matching allowedExtensions
// (using the same filter rules as Watcher, excluding hidden and temporary download files).
func CountMatchingFiles(dir string, allowedExtensions []string) int64 {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return 0
	}
	entries, err := os.ReadDir(trimmed)
	if err != nil {
		return 0
	}
	allowed := normalizeAllowedExtensions(allowedExtensions)
	var count int64
	for _, entry := range entries {
		if matchDirEntry(entry, allowed) {
			count++
		}
	}
	return count
}

// WaitStable waits until path stops changing in size and mtime across consecutive checks
// and is readable, preventing partial reads while a scanner is still writing.
func WaitStable(ctx context.Context, path string, delay time.Duration, maxRetries int) error {
	prev, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat file: %w", err)
	}
	if prev.IsDir() {
		return fmt.Errorf("path is a directory: %s", path)
	}

	if delay <= 0 || maxRetries <= 0 {
		if prev.Size() <= 0 {
			return errors.New("file is empty")
		}
		return verifyReadable(path)
	}

	for attempt := 0; attempt < maxRetries; attempt++ {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}

		cur, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("stat file during stability check: %w", err)
		}
		if cur.Size() > 0 && cur.Size() == prev.Size() && cur.ModTime().Equal(prev.ModTime()) {
			if rerr := verifyReadable(path); rerr == nil {
				return nil
			}
		}
		prev = cur
	}
	return fmt.Errorf("file did not stabilize after %d checks: %s", maxRetries, path)
}

func verifyReadable(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return f.Close()
}
