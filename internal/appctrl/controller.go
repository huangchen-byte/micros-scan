package appctrl

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"micros-scan/internal/autostart"
	"micros-scan/internal/config"
	"micros-scan/internal/httpserver"
	"micros-scan/internal/logging"
	"micros-scan/internal/recognizer"
	"micros-scan/internal/recognizer/barcode"
	"micros-scan/internal/recognizer/qrengine"
	"micros-scan/internal/service"
	"micros-scan/internal/uploader"
)

// MonitorUpdater receives live configuration updates after an atomic apply.
type MonitorUpdater interface {
	UpdateConfig(cfg *config.Config)
}

// ApplyStage identifies the phase at which ApplyConfig failed.
type ApplyStage string

const (
	StageValidate  ApplyStage = "validate"
	StageAutoStart ApplyStage = "autostart"
	StageSave      ApplyStage = "save"
)

// ApplyError reports which stage failed during ApplyConfig while preserving the underlying cause.
type ApplyError struct {
	Stage ApplyStage
	Err   error
}

func (e *ApplyError) Error() string {
	return fmt.Sprintf("apply config (%s): %v", e.Stage, e.Err)
}

func (e *ApplyError) Unwrap() error {
	return e.Err
}

// Options configures a Controller constructed from explicit dependencies (used by tests and UI defaults).
type Options struct {
	Config           *config.Config
	ConfigPath       string
	CustomConfigPath string
	Pipeline         *recognizer.Pipeline
	Monitor          MonitorUpdater
	Logger           *slog.Logger
	SaveConfig       func(path string, cfg *config.Config) error
	SetAutoStart     func(enabled bool) error
}

// Controller owns the authoritative runtime configuration, atomic config commit/rollback
// transactions, live reload propagation to recognizer/monitor modules, and runtime lifecycle.
type Controller struct {
	txMu sync.Mutex

	cfgMu sync.RWMutex
	cfg   *config.Config

	cfgPath          string
	customConfigPath string

	logMgr   *logging.Manager
	logger   *slog.Logger
	qrRec    *qrengine.Recognizer
	pipeline *recognizer.Pipeline
	up       *uploader.HTTPUploader
	mgr      *service.Manager
	monitor  MonitorUpdater
	httpSrv  *httpserver.Server
	autoMgr  *autostart.Manager

	saveConfig   func(path string, cfg *config.Config) error
	setAutoStart func(enabled bool) error

	shutdownMu sync.Mutex
	stopped    bool
}

// New constructs a Controller around the provided options with safe defaults.
func New(opts Options) *Controller {
	cfg := opts.Config
	if cfg == nil {
		cfg = config.Default()
	}
	cfgPath := strings.TrimSpace(opts.ConfigPath)
	if cfgPath == "" {
		cfgPath = config.DefaultConfigPath()
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	saveFn := opts.SaveConfig
	if saveFn == nil {
		saveFn = config.Save
	}

	return &Controller{
		cfg:              cfg.Clone(),
		cfgPath:          cfgPath,
		customConfigPath: strings.TrimSpace(opts.CustomConfigPath),
		logger:           logger,
		pipeline:         opts.Pipeline,
		monitor:          opts.Monitor,
		saveConfig:       saveFn,
		setAutoStart:     opts.SetAutoStart,
	}
}

// Open loads configuration, ensures runtime directories exist, and initializes the full runtime stack.
func Open(customConfigPath string) (*Controller, error) {
	customConfigPath = strings.TrimSpace(customConfigPath)
	cfg, resolvedPath, err := config.Load(customConfigPath)
	if err != nil {
		return nil, err
	}
	if err := cfg.EnsureRuntimeDirs(resolvedPath); err != nil {
		return nil, fmt.Errorf("初始化运行目录失败: %w", err)
	}

	logMgr, err := logging.NewManager(logging.Options{
		Dir:        cfg.Logging.Dir,
		Level:      cfg.Logging.Level,
		MaxSizeMB:  cfg.Logging.MaxSizeMB,
		MaxAgeDays: cfg.Logging.MaxAgeDays,
	})
	if err != nil {
		return nil, fmt.Errorf("初始化日志失败: %w", err)
	}
	logger := logMgr.Logger
	logger.Info("配置加载完成", slog.String("path", resolvedPath))

	qrRec := qrengine.NewRecognizer(qrengine.Options{
		Enabled:  cfg.QRCode.Enabled,
		PoolSize: cfg.Worker.Concurrency,
		Logger:   logger,
	})
	barRec := barcode.NewRecognizer(cfg.Barcode.Formats, cfg.Barcode.TryHarder, logger)
	pipeline := recognizer.NewPipeline(qrRec, barRec, cfg, logger)
	up := uploader.NewHTTPUploader(logger)
	mgr := service.NewManager(cfg, pipeline, up, logger)
	httpSrv := httpserver.NewServer(qrRec, logger)
	autoMgr := autostart.NewManager()

	return &Controller{
		cfg:              cfg.Clone(),
		cfgPath:          resolvedPath,
		customConfigPath: customConfigPath,
		logMgr:           logMgr,
		logger:           logger,
		qrRec:            qrRec,
		pipeline:         pipeline,
		up:               up,
		mgr:              mgr,
		monitor:          mgr,
		httpSrv:          httpSrv,
		autoMgr:          autoMgr,
		saveConfig:       config.Save,
		setAutoStart: func(enabled bool) error {
			return autoMgr.Apply(enabled, customConfigPath)
		},
	}, nil
}

// Config returns a deep copy of the active authoritative configuration.
func (c *Controller) Config() *config.Config {
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return c.cfg.Clone()
}

// ConfigPath returns the resolved TOML configuration file path.
func (c *Controller) ConfigPath() string {
	return c.cfgPath
}

// MinimizeToTray reports whether closing the main window should hide it to the system tray.
func (c *Controller) MinimizeToTray() bool {
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return c.cfg.App.MinimizeToTray
}

// StartMinimized reports whether autostart launches should begin hidden in the system tray.
func (c *Controller) StartMinimized() bool {
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return c.cfg.App.StartMinimized
}

// Logger returns the runtime slog.Logger.
func (c *Controller) Logger() *slog.Logger {
	return c.logger
}

// LogRing returns the in-memory ring buffer backing the live logs view, or nil when absent.
func (c *Controller) LogRing() *logging.RingBuffer {
	if c.logMgr == nil {
		return nil
	}
	return c.logMgr.Ring
}

// Manager returns the directory monitoring manager, or nil when not bootstrapped via Open.
func (c *Controller) Manager() *service.Manager {
	return c.mgr
}

// Pipeline returns the recognition pipeline.
func (c *Controller) Pipeline() *recognizer.Pipeline {
	return c.pipeline
}

// HTTP returns the local HTTP debug server, or nil when not bootstrapped via Open.
func (c *Controller) HTTP() *httpserver.Server {
	return c.httpSrv
}

// SetOnChange wires a repaint/invalidation callback into runtime state producers.
func (c *Controller) SetOnChange(fn func()) {
	if c.mgr != nil {
		c.mgr.SetOnChange(fn)
	}
	if c.httpSrv != nil {
		c.httpSrv.SetOnChange(fn)
	}
	if c.logMgr != nil && c.logMgr.Ring != nil {
		c.logMgr.Ring.SetOnChange(fn)
	}
}

// SyncAutoStartOnStartup synchronizes OS launch-at-login registration when running outside temp dirs.
func (c *Controller) SyncAutoStartOnStartup() (bool, error) {
	if c.autoMgr == nil {
		return false, nil
	}
	return c.autoMgr.SyncOnStartup(c.Config().App.AutoStart, c.customConfigPath)
}

// StartHeadless starts the directory monitor and, when enabled, the local HTTP debug server.
func (c *Controller) StartHeadless(ctx context.Context) error {
	if c.mgr != nil {
		if err := c.mgr.Start(ctx); err != nil {
			return err
		}
	}
	cfg := c.Config()
	if cfg.HTTP.Enabled && c.httpSrv != nil {
		if err := c.httpSrv.Start(cfg.HTTP); err != nil {
			if c.mgr != nil {
				c.mgr.Stop()
			}
			return err
		}
	}
	return nil
}

// StartHTTPAutoIfEnabled starts the local HTTP debug server when enabled in configuration.
func (c *Controller) StartHTTPAutoIfEnabled() error {
	cfg := c.Config()
	if cfg.HTTP.Enabled && c.httpSrv != nil {
		return c.httpSrv.Start(cfg.HTTP)
	}
	return nil
}

// ApplyConfig validates, syncs OS autostart (with rollback on save failure), persists TOML,
// updates the authoritative config, and propagates live changes to pipeline and monitor.
func (c *Controller) ApplyConfig(next *config.Config) (*config.Config, error) {
	c.txMu.Lock()
	defer c.txMu.Unlock()
	return c.applyConfigLocked(next)
}

// SetDarkMode persists and propagates only the dark_mode flag atomically.
func (c *Controller) SetDarkMode(dark bool) (*config.Config, error) {
	c.txMu.Lock()
	defer c.txMu.Unlock()
	cp := c.Config()
	cp.App.DarkMode = dark
	return c.applyConfigLocked(cp)
}

func (c *Controller) applyConfigLocked(next *config.Config) (*config.Config, error) {
	cp := next.Clone()
	if err := cp.Validate(); err != nil {
		return nil, &ApplyError{Stage: StageValidate, Err: err}
	}

	prev := c.Config()
	autoStartChanged := cp.App.AutoStart != prev.App.AutoStart
	autoStartSynced := false
	if autoStartChanged && c.setAutoStart != nil {
		if err := c.setAutoStart(cp.App.AutoStart); err != nil {
			return nil, &ApplyError{Stage: StageAutoStart, Err: err}
		}
		autoStartSynced = true
	}

	if err := c.saveConfig(c.cfgPath, cp); err != nil {
		if autoStartSynced {
			_ = c.setAutoStart(prev.App.AutoStart)
		}
		return nil, &ApplyError{Stage: StageSave, Err: err}
	}

	c.cfgMu.Lock()
	c.cfg = cp.Clone()
	c.cfgMu.Unlock()

	if c.pipeline != nil {
		var bar recognizer.BarcodeDecoder
		if !c.pipeline.HasBarcode() ||
			cp.Barcode.TryHarder != prev.Barcode.TryHarder ||
			!slices.Equal(cp.Barcode.Formats, prev.Barcode.Formats) {
			bar = barcode.NewRecognizer(cp.Barcode.Formats, cp.Barcode.TryHarder, c.logger)
		}
		c.pipeline.UpdateConfig(cp, bar)
	}
	if c.monitor != nil {
		c.monitor.UpdateConfig(cp)
	}

	return cp.Clone(), nil
}

// Shutdown idempotently stops the HTTP server, directory monitor, QR engine, and logger.
func (c *Controller) Shutdown() {
	c.shutdownMu.Lock()
	if c.stopped {
		c.shutdownMu.Unlock()
		return
	}
	c.stopped = true
	c.shutdownMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if c.httpSrv != nil {
		_ = c.httpSrv.Stop(ctx)
	}
	if c.mgr != nil {
		c.mgr.Stop()
	}
	if c.up != nil {
		c.up.Close()
	}
	if c.qrRec != nil {
		_ = c.qrRec.Close()
	}
	if c.logMgr != nil {
		_ = c.logMgr.Close()
	}
}
