package logging

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const DefaultRingCapacity = 1000

// Entry represents a structured log line kept in the UI ring buffer.
type Entry struct {
	Time    time.Time
	Level   slog.Level
	TraceID string
	Message string
	Attrs   string
}

// RingBuffer stores the most recent log entries in memory for live UI display.
type RingBuffer struct {
	mu       sync.RWMutex
	capacity int
	version  uint64
	entries  []Entry
	onChange func()
}

// NewRingBuffer creates a bounded in-memory log buffer.
func NewRingBuffer(capacity int) *RingBuffer {
	if capacity <= 0 {
		capacity = DefaultRingCapacity
	}
	return &RingBuffer{
		capacity: capacity,
		entries:  make([]Entry, 0, capacity),
	}
}

// SetOnChange registers a callback invoked whenever a new entry is appended or cleared.
func (rb *RingBuffer) SetOnChange(fn func()) {
	rb.mu.Lock()
	rb.onChange = fn
	rb.mu.Unlock()
}

// Version returns a monotonic counter incremented on every Append or Clear.
func (rb *RingBuffer) Version() uint64 {
	rb.mu.RLock()
	defer rb.mu.RUnlock()
	return rb.version
}

// Append adds an entry to the ring buffer, evicting the oldest if at capacity.
func (rb *RingBuffer) Append(e Entry) {
	rb.mu.Lock()
	if len(rb.entries) >= rb.capacity {
		copy(rb.entries, rb.entries[1:])
		rb.entries[len(rb.entries)-1] = e
	} else {
		rb.entries = append(rb.entries, e)
	}
	rb.version++
	cb := rb.onChange
	rb.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// Clear removes all buffered log entries.
func (rb *RingBuffer) Clear() {
	rb.mu.Lock()
	rb.entries = rb.entries[:0]
	rb.version++
	cb := rb.onChange
	rb.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// Snapshot returns a copy of buffered entries filtered by minLevel and keyword (newest first when newestFirst is true).
func (rb *RingBuffer) Snapshot(minLevel slog.Level, keyword string, newestFirst bool) []Entry {
	rb.mu.RLock()
	defer rb.mu.RUnlock()

	kw := strings.ToLower(strings.TrimSpace(keyword))
	out := make([]Entry, 0, len(rb.entries))
	for _, e := range rb.entries {
		if e.Level < minLevel {
			continue
		}
		if kw != "" {
			hay := strings.ToLower(e.Message + " " + e.TraceID + " " + e.Attrs)
			if !strings.Contains(hay, kw) {
				continue
			}
		}
		out = append(out, e)
	}
	if newestFirst {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out
}

// Options configures the application logger.
type Options struct {
	Dir        string
	Level      string
	MaxSizeMB  int
	MaxAgeDays int
	Stdout     io.Writer
	Ring       *RingBuffer
}

// Manager owns the slog.Logger and underlying rolling log files.
type Manager struct {
	Logger *slog.Logger
	Ring   *RingBuffer
	Dir    string

	infoFile  *rollingFile
	errorFile *rollingFile
}

// NewManager initializes a Manager writing to stdout, rolling files, and an optional ring buffer.
func NewManager(opts Options) (*Manager, error) {
	if opts.Ring == nil {
		opts.Ring = NewRingBuffer(DefaultRingCapacity)
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.MaxSizeMB <= 0 {
		opts.MaxSizeMB = 100
	}
	maxBytes := int64(opts.MaxSizeMB) * 1024 * 1024

	var infoFile, errorFile *rollingFile
	if strings.TrimSpace(opts.Dir) != "" {
		if err := os.MkdirAll(opts.Dir, 0o755); err != nil {
			return nil, fmt.Errorf("create log dir %s: %w", opts.Dir, err)
		}
		var err error
		infoFile, err = newRollingFile(opts.Dir, "micros-scan-info", maxBytes, opts.MaxAgeDays)
		if err != nil {
			return nil, err
		}
		errorFile, err = newRollingFile(opts.Dir, "micros-scan-error", maxBytes, opts.MaxAgeDays)
		if err != nil {
			_ = infoFile.Close()
			return nil, err
		}
	}

	level := ParseLevel(opts.Level)
	h := &fanoutHandler{
		minLevel:  level,
		stdout:    opts.Stdout,
		infoFile:  infoFile,
		errorFile: errorFile,
		ring:      opts.Ring,
		mu:        &sync.Mutex{},
	}

	return &Manager{
		Logger:    slog.New(h),
		Ring:      opts.Ring,
		Dir:       opts.Dir,
		infoFile:  infoFile,
		errorFile: errorFile,
	}, nil
}

// Close flushes and closes the open log files.
func (m *Manager) Close() error {
	if m == nil {
		return nil
	}
	var firstErr error
	if m.infoFile != nil {
		if err := m.infoFile.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if m.errorFile != nil {
		if err := m.errorFile.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// ParseLevel converts a string log level to slog.Level.
func ParseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// NewTraceID generates a 16-character random hexadecimal trace identifier.
func NewTraceID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%016x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// WithTrace attaches trace_id to logger.
func WithTrace(logger *slog.Logger, traceID string) *slog.Logger {
	if logger == nil {
		logger = slog.Default()
	}
	return logger.With(slog.String("trace_id", traceID))
}

type fanoutHandler struct {
	minLevel  slog.Level
	stdout    io.Writer
	infoFile  *rollingFile
	errorFile *rollingFile
	ring      *RingBuffer
	mu        *sync.Mutex
	attrs     []slog.Attr
	groups    []string
}

func (h *fanoutHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.minLevel
}

func (h *fanoutHandler) Handle(_ context.Context, r slog.Record) error {
	var traceID string
	var attrParts []string

	collectAttr := func(a slog.Attr) {
		if a.Key == "" {
			return
		}
		if a.Key == "trace_id" {
			traceID = a.Value.String()
			return
		}
		prefix := ""
		if len(h.groups) > 0 {
			prefix = strings.Join(h.groups, ".") + "."
		}
		attrParts = append(attrParts, fmt.Sprintf("%s%s=%s", prefix, a.Key, a.Value.String()))
	}

	for _, a := range h.attrs {
		collectAttr(a)
	}
	r.Attrs(func(a slog.Attr) bool {
		collectAttr(a)
		return true
	})

	tidLabel := traceID
	if tidLabel == "" {
		tidLabel = "N/A"
	}
	attrsJoined := strings.Join(attrParts, " ")

	ts := r.Time
	if ts.IsZero() {
		ts = time.Now()
	}
	line := fmt.Sprintf("%s | %-5s | [TID:%s] | %s",
		ts.Format("2006-01-02 15:04:05.000"),
		r.Level.String(),
		tidLabel,
		r.Message,
	)
	if attrsJoined != "" {
		line += " | " + attrsJoined
	}
	line += "\n"

	h.mu.Lock()
	if h.stdout != nil {
		_, _ = io.WriteString(h.stdout, line)
	}
	if h.infoFile != nil {
		_ = h.infoFile.WriteLine(ts, line)
	}
	if h.errorFile != nil && r.Level >= slog.LevelError {
		_ = h.errorFile.WriteLine(ts, line)
	}
	h.mu.Unlock()

	if h.ring != nil {
		h.ring.Append(Entry{
			Time:    ts,
			Level:   r.Level,
			TraceID: tidLabel,
			Message: r.Message,
			Attrs:   attrsJoined,
		})
	}
	return nil
}

func (h *fanoutHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	cp := *h
	cp.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	return &cp
}

func (h *fanoutHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	cp := *h
	cp.groups = append(append([]string(nil), h.groups...), name)
	return &cp
}

type rollingFile struct {
	dir        string
	prefix     string
	maxBytes   int64
	maxAgeDays int

	currentDate string
	size        int64
	file        *os.File
}

func newRollingFile(dir, prefix string, maxBytes int64, maxAgeDays int) (*rollingFile, error) {
	rf := &rollingFile{
		dir:        dir,
		prefix:     prefix,
		maxBytes:   maxBytes,
		maxAgeDays: maxAgeDays,
	}
	if err := rf.openCurrent(time.Now()); err != nil {
		return nil, err
	}
	return rf, nil
}

func (rf *rollingFile) activePath() string {
	return filepath.Join(rf.dir, rf.prefix+".log")
}

func (rf *rollingFile) openCurrent(now time.Time) error {
	path := rf.activePath()
	info, err := os.Stat(path)
	if err == nil {
		rf.currentDate = info.ModTime().Format("2006-01-02")
		rf.size = info.Size()
	} else {
		rf.currentDate = now.Format("2006-01-02")
		rf.size = 0
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("open log file %s: %w", path, err)
	}
	rf.file = f
	return nil
}

func (rf *rollingFile) WriteLine(now time.Time, line string) error {
	if rf.file == nil {
		if err := rf.openCurrent(now); err != nil {
			return err
		}
	}
	today := now.Format("2006-01-02")
	needRotate := (rf.currentDate != "" && rf.currentDate != today) ||
		(rf.maxBytes > 0 && rf.size+int64(len(line)) > rf.maxBytes)

	if needRotate && rf.size > 0 {
		if err := rf.rotate(rf.currentDate, now); err != nil {
			return err
		}
	}

	n, err := io.WriteString(rf.file, line)
	rf.size += int64(n)
	if rf.currentDate == "" {
		rf.currentDate = today
	}
	return err
}

func (rf *rollingFile) rotate(archiveDate string, now time.Time) error {
	if rf.file != nil {
		_ = rf.file.Close()
		rf.file = nil
	}
	if archiveDate == "" {
		archiveDate = now.Format("2006-01-02")
	}

	idx := 0
	var archivePath string
	for {
		name := fmt.Sprintf("%s_%s_%d.log", archiveDate, rf.prefix, idx)
		candidate := filepath.Join(rf.dir, name)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			archivePath = candidate
			break
		}
		idx++
	}
	_ = os.Rename(rf.activePath(), archivePath)
	rf.cleanupOld(now)
	rf.currentDate = now.Format("2006-01-02")
	rf.size = 0
	f, err := os.OpenFile(rf.activePath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	rf.file = f
	return nil
}

func (rf *rollingFile) cleanupOld(now time.Time) {
	if rf.maxAgeDays <= 0 {
		return
	}
	cutoff := now.Add(-time.Duration(rf.maxAgeDays) * 24 * time.Hour)
	entries, err := os.ReadDir(rf.dir)
	if err != nil {
		return
	}
	suffix := "_" + rf.prefix + "_"
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.Contains(name, suffix) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(rf.dir, name))
		}
	}
}

func (rf *rollingFile) Close() error {
	if rf.file == nil {
		return nil
	}
	err := rf.file.Close()
	rf.file = nil
	return err
}
