package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"micros-scan/internal/config"
	"micros-scan/internal/logging"
	"micros-scan/internal/recognizer"
	"micros-scan/internal/uploader"
	"micros-scan/internal/watcher"
)

type fileRecognizer interface {
	Recognize(img image.Image, log *slog.Logger) (*recognizer.RecognizeResult, error)
}

type fileUploader interface {
	Upload(ctx context.Context, req uploader.UploadRequest) error
}

type taskItem struct {
	path         string
	originalName string
	retryID      string
	isRetry      bool
	done         func()
}

// Manager coordinates directory watching, worker pool execution, recognition,
// remote upload with retries, file archiving, and task history/retry.
type Manager struct {
	mu       sync.Mutex
	cfg      *config.Config
	pipeline fileRecognizer
	uploader fileUploader
	store    *RecordStore
	logger   *slog.Logger
	onChange func()

	running  bool
	inQueue  atomic.Int64
	w        *watcher.Watcher
	queue    chan taskItem
	cancel   context.CancelFunc
	stopCh   chan struct{}
	wg       *sync.WaitGroup
	retrying map[string]struct{}
}

// NewManager constructs a Manager for the given pipeline, uploader, and config.
func NewManager(cfg *config.Config, pipeline *recognizer.Pipeline, up *uploader.HTTPUploader, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	if up == nil {
		up = uploader.NewHTTPUploader(logger)
	}
	var rec fileRecognizer
	if pipeline != nil {
		rec = pipeline
	}
	return newManagerWithDeps(cfg, rec, up, logger)
}

func newManagerWithDeps(cfg *config.Config, rec fileRecognizer, up fileUploader, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		cfg:      cfg.Clone(),
		pipeline: rec,
		uploader: up,
		store:    NewRecordStore(500),
		logger:   logger,
		retrying: make(map[string]struct{}),
	}
}

// SetOnChange registers a callback triggered when monitor status or task records change.
func (m *Manager) SetOnChange(fn func()) {
	m.mu.Lock()
	m.onChange = fn
	m.mu.Unlock()
}

func (m *Manager) notify() {
	m.mu.Lock()
	cb := m.onChange
	m.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// Running reports whether the directory monitor and workers are currently active.
func (m *Manager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

// UpdateConfig updates the active configuration. If running, it does not restart
// the monitor automatically unless RestartIfNeeded is desired; callers can Stop/Start.
func (m *Manager) UpdateConfig(cfg *config.Config) {
	m.mu.Lock()
	m.cfg = cfg.Clone()
	m.mu.Unlock()
	m.notify()
}

// RecordsVersion returns the monotonic record mutation counter and aggregate stats without copying the records slice.
func (m *Manager) RecordsVersion() (uint64, Stats) {
	return m.store.VersionAndStats(m.inQueue.Load())
}

// Snapshot returns current task records and aggregate stats.
func (m *Manager) Snapshot() ([]TaskRecord, Stats) {
	return m.store.Snapshot(m.inQueue.Load())
}

// PendingFileCount returns the number of matching files currently waiting in the active read directory.
func (m *Manager) PendingFileCount() int64 {
	m.mu.Lock()
	dir := m.cfg.Listen.ReadPath
	exts := append([]string(nil), m.cfg.Listen.AllowedExtensions...)
	m.mu.Unlock()
	return watcher.CountMatchingFiles(dir, exts)
}

// EnsureArchiveDir resolves the archive directory for status and creates it when non-empty.
func (m *Manager) EnsureArchiveDir(status TaskStatus) (string, error) {
	m.mu.Lock()
	backPath := m.cfg.Listen.BackPath
	m.mu.Unlock()
	dir := ArchiveDir(backPath, status)
	if dir == "" {
		return "", nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// Start initializes directories, worker goroutines, and the directory watcher.
func (m *Manager) Start(parent context.Context) error {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return nil
	}
	cfg := m.cfg.Clone()
	if err := cfg.ValidateForMonitor(); err != nil {
		m.mu.Unlock()
		return err
	}

	if err := os.MkdirAll(cfg.Listen.ReadPath, 0o755); err != nil {
		m.mu.Unlock()
		return fmt.Errorf("create read_path %s: %w", cfg.Listen.ReadPath, err)
	}
	if strings.TrimSpace(cfg.Listen.BackPath) != "" {
		if err := os.MkdirAll(cfg.Listen.BackPath, 0o755); err != nil {
			m.mu.Unlock()
			return fmt.Errorf("create back_path %s: %w", cfg.Listen.BackPath, err)
		}
	}

	ctx, cancel := context.WithCancel(parent)
	stopCh := make(chan struct{})
	queue := make(chan taskItem, cfg.Worker.QueueSize)
	wg := &sync.WaitGroup{}

	w := watcher.New(watcher.Options{
		Dir:                 cfg.Listen.ReadPath,
		PollInterval:        time.Duration(cfg.Listen.PollIntervalMS) * time.Millisecond,
		ScanExistingOnStart: cfg.Listen.ScanExistingOnStart,
		AllowedExtensions:   cfg.Listen.AllowedExtensions,
		Logger:              m.logger,
		OnFile: func(path string, done func()) {
			select {
			case <-stopCh:
				callDone(done)
				return
			default:
			}
			item := taskItem{
				path:         path,
				originalName: filepath.Base(path),
				done:         done,
			}
			m.inQueue.Add(1)
			select {
			case queue <- item:
				m.notify()
			case <-stopCh:
				m.inQueue.Add(-1)
				callDone(done)
			case <-ctx.Done():
				m.inQueue.Add(-1)
				callDone(done)
			default:
				// Mirror CALLER_RUNS backpressure when queue is full.
				m.logger.Warn("扫描队列饱和，在当前调度线程执行", slog.String("file", item.originalName), slog.Int("queue_size", cfg.Worker.QueueSize))
				m.handleTask(ctx, item)
			}
		},
	})

	for i := 0; i < cfg.Worker.Concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range queue {
				select {
				case <-stopCh:
					// Stop requested before this queued task started: keep the original
					// file untouched in read_path instead of archiving it as error_.
					m.inQueue.Add(-1)
					callDone(item.done)
					continue
				default:
				}
				m.handleTask(ctx, item)
			}
		}()
	}

	m.w = w
	m.queue = queue
	m.cancel = cancel
	m.stopCh = stopCh
	m.wg = wg
	m.running = true
	m.mu.Unlock()

	if err := w.Start(ctx); err != nil {
		m.mu.Lock()
		if m.w == w {
			m.w = nil
			m.queue = nil
			m.cancel = nil
			m.stopCh = nil
			m.wg = nil
			m.running = false
		}
		m.mu.Unlock()
		close(stopCh)
		cancel()
		close(queue)
		wg.Wait()
		return fmt.Errorf("start watcher: %w", err)
	}

	m.logger.Info("文件监控已启动",
		slog.String("read_path", cfg.Listen.ReadPath),
		slog.String("back_path", cfg.Listen.BackPath),
		slog.Int("poll_interval_ms", cfg.Listen.PollIntervalMS),
		slog.Int("concurrency", cfg.Worker.Concurrency),
	)
	m.notify()
	return nil
}

// Stop halts directory polling, skips unstarted queued items (leaving their files
// untouched in read_path), and waits up to ShutdownWaitSec for in-flight tasks to finish.
func (m *Manager) Stop() {
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return
	}
	w := m.w
	queue := m.queue
	cancel := m.cancel
	stopCh := m.stopCh
	wg := m.wg
	waitSec := m.cfg.Worker.ShutdownWaitSec
	m.running = false
	m.w = nil
	m.queue = nil
	m.cancel = nil
	m.stopCh = nil
	m.wg = nil
	m.mu.Unlock()

	m.logger.Info("正在停止文件监控...")
	if stopCh != nil {
		close(stopCh)
	}
	if w != nil {
		w.Stop()
	}
	if queue != nil {
		close(queue)
	}

	doneCh := make(chan struct{})
	go func() {
		if wg != nil {
			wg.Wait()
		}
		close(doneCh)
	}()

	timeout := time.Duration(waitSec) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	select {
	case <-doneCh:
	case <-time.After(timeout):
		m.logger.Warn("等待在途扫描任务完成超时，触发取消", slog.Duration("timeout", timeout))
		if cancel != nil {
			cancel()
		}
		<-doneCh
	}
	if cancel != nil {
		cancel()
	}

	m.logger.Info("文件监控已停止")
	m.notify()
}

// RetryRecord re-processes a previously failed or errored archived file asynchronously.
func (m *Manager) RetryRecord(id string) error {
	rec, ok := m.store.Get(id)
	if !ok {
		return fmt.Errorf("未找到任务记录: %s", id)
	}
	if rec.Status == StatusSuccess {
		return errors.New("该记录已上传成功，无需重试")
	}
	if strings.TrimSpace(rec.ArchivePath) == "" {
		return errors.New("该记录没有保留备份文件，无法重试")
	}
	if _, err := os.Stat(rec.ArchivePath); err != nil {
		return fmt.Errorf("备份文件不存在 (%s): %w", rec.ArchivePath, err)
	}

	m.mu.Lock()
	if _, busy := m.retrying[id]; busy {
		m.mu.Unlock()
		return errors.New("该记录正在重试中")
	}
	m.retrying[id] = struct{}{}
	m.mu.Unlock()

	go func() {
		defer func() {
			m.mu.Lock()
			delete(m.retrying, id)
			m.mu.Unlock()
		}()
		orig := rec.FileName
		if orig == "" {
			orig = stripArchivePrefix(filepath.Base(rec.ArchivePath))
		}
		m.processItem(context.Background(), taskItem{
			path:         rec.ArchivePath,
			originalName: orig,
			retryID:      id,
			isRetry:      true,
		})
	}()
	return nil
}

func callDone(done func()) {
	if done != nil {
		done()
	}
}

func (m *Manager) handleTask(ctx context.Context, item taskItem) {
	defer func() {
		m.inQueue.Add(-1)
		callDone(item.done)
		m.notify()
	}()
	m.processItem(ctx, item)
}

func (m *Manager) processItem(ctx context.Context, item taskItem) {
	start := time.Now()
	traceID := logging.NewTraceID()
	log := logging.WithTrace(m.logger, traceID)

	m.mu.Lock()
	cfg := m.cfg.Clone()
	m.mu.Unlock()

	origName := item.originalName
	if origName == "" {
		origName = stripArchivePrefix(filepath.Base(item.path))
	}

	rec := TaskRecord{
		ID:         item.retryID,
		TraceID:    traceID,
		FileName:   origName,
		SourcePath: item.path,
		Status:     StatusError,
		Timestamp:  start,
	}
	if rec.ID == "" {
		rec.ID = traceID
	}

	archivePrefix := prefixError
	defer func() {
		targetDir := ArchiveDir(cfg.Listen.BackPath, rec.Status)
		archivedPath, archErr := archiveFile(item.path, targetDir, archivePrefix, origName)
		if archErr != nil {
			log.Error("归档文件失败", slog.String("file", origName), slog.Any("error", archErr))
			if rec.ErrorMsg == "" {
				rec.ErrorMsg = archErr.Error()
			}
		} else {
			rec.ArchivePath = archivedPath
			if archivedPath != "" {
				log.Info("文件已归档", slog.String("dest", archivedPath))
			}
		}
		rec.DurationMS = time.Since(start).Milliseconds()
		if item.isRetry {
			m.store.Update(rec)
		} else {
			m.store.Add(rec)
		}
		m.notify()
	}()

	log.Info("开始处理文件", slog.String("path", item.path), slog.Bool("is_retry", item.isRetry))

	if !item.isRetry {
		delay := time.Duration(cfg.Listen.StableCheckDelayMS) * time.Millisecond
		if err := watcher.WaitStable(ctx, item.path, delay, cfg.Listen.StableCheckRetries); err != nil {
			log.Warn("文件写入未稳定或已不可用", slog.String("file", origName), slog.Any("error", err))
			rec.ErrorMsg = err.Error()
			return
		}
	}

	rawBytes, err := os.ReadFile(item.path)
	if err != nil {
		log.Error("读取图片文件失败", slog.String("file", origName), slog.Any("error", err))
		rec.ErrorMsg = err.Error()
		return
	}

	img, err := recognizer.DecodeImage(bytes.NewReader(rawBytes))
	if err != nil {
		log.Error("解析图片内容失败", slog.String("file", origName), slog.Any("error", err))
		rec.ErrorMsg = err.Error()
		return
	}

	res, err := m.pipeline.Recognize(img, log)
	if err != nil {
		log.Error("识别流水线异常", slog.String("file", origName), slog.Any("error", err))
		rec.ErrorMsg = err.Error()
		return
	}
	if res == nil || strings.TrimSpace(res.Code) == "" {
		log.Error("二维码和条码均未识别到内容", slog.String("file", origName))
		rec.ErrorMsg = "未识别到二维码或条形码"
		return
	}

	rec.RecognizedCode = res.Code
	rec.Engine = res.Source

	uploadFileName := res.Code + "_" + origName
	connTimeout := time.Duration(cfg.Listen.ConnectTimeoutMS) * time.Millisecond
	readTimeout := time.Duration(cfg.Listen.ReadTimeoutMS) * time.Millisecond

	uploadURL := cfg.Listen.EffectiveUploadURL()
	if err := m.uploader.Upload(ctx, uploader.UploadRequest{
		URL:            uploadURL,
		RawImage:       rawBytes,
		FileName:       uploadFileName,
		RemoteSavePath: cfg.Listen.RemoteSavePath,
		ConnectTimeout: connTimeout,
		ReadTimeout:    readTimeout,
		RetryCount:     cfg.Listen.UploadRetryCount,
		Logger:         log,
	}); err != nil {
		log.Error("文件上传失败", slog.String("file", origName), slog.Any("error", err))
		rec.Status = StatusFailed
		rec.ErrorMsg = err.Error()
		archivePrefix = prefixUploadFailed
		return
	}

	rec.Status = StatusSuccess
	rec.ErrorMsg = ""
	archivePrefix = prefixUploadSuccess
	log.Info("文件处理完成", slog.String("file", origName), slog.String("code", res.Code))
}
