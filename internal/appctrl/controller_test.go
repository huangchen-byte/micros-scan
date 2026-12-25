package appctrl

import (
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"micros-scan/internal/config"
	"micros-scan/internal/logging"
	"micros-scan/internal/recognizer"
)

type spyMonitor struct {
	calls   int
	lastCfg *config.Config
}

func (s *spyMonitor) UpdateConfig(cfg *config.Config) {
	s.calls++
	s.lastCfg = cfg.Clone()
}

func TestControllerApplyConfigPersistsAndPropagatesWithRealLogger(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config", "config.toml")
	cfg := config.Default()

	logMgr, err := logging.NewManager(logging.Options{
		Dir:    "",
		Level:  "debug",
		Stdout: io.Discard,
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}
	defer logMgr.Close()

	pipe := recognizer.NewPipeline(nil, nil, cfg, logMgr.Logger)
	mon := &spyMonitor{}
	ctrl := New(Options{
		Config:     cfg,
		ConfigPath: cfgPath,
		Pipeline:   pipe,
		Monitor:    mon,
		Logger:     logMgr.Logger,
		SaveConfig: config.Save,
	})

	next := ctrl.Config()
	next.Listen.PollIntervalMS = 2500
	next.Barcode.Formats = []string{"CODE_128", "INVALID_FMT_TEST"}

	applied, err := ctrl.ApplyConfig(next)
	if err != nil {
		t.Fatalf("ApplyConfig failed: %v", err)
	}
	if applied.Listen.PollIntervalMS != 2500 {
		t.Fatalf("expected applied poll_interval_ms=2500, got %d", applied.Listen.PollIntervalMS)
	}
	if ctrl.Config().Listen.PollIntervalMS != 2500 {
		t.Fatalf("expected authoritative config updated to 2500, got %d", ctrl.Config().Listen.PollIntervalMS)
	}
	if mon.calls != 1 || mon.lastCfg.Listen.PollIntervalMS != 2500 {
		t.Fatalf("expected monitor updated once with 2500, got calls=%d cfg=%+v", mon.calls, mon.lastCfg)
	}
	if pipe.Barcode() == nil {
		t.Fatal("expected pipeline barcode decoder rebuilt")
	}

	reloaded, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("reload persisted config failed: %v", err)
	}
	if reloaded.Listen.PollIntervalMS != 2500 {
		t.Fatalf("expected persisted poll_interval_ms=2500, got %d", reloaded.Listen.PollIntervalMS)
	}

	warnings := logMgr.Ring.Snapshot(slog.LevelWarn, "INVALID_FMT_TEST", false)
	if len(warnings) == 0 {
		t.Fatal("expected invalid barcode format warning recorded in controller logger ring buffer")
	}
}

func TestControllerApplyConfigValidationFailure(t *testing.T) {
	cfg := config.Default()
	mon := &spyMonitor{}
	autoCalls := 0
	saveCalls := 0

	ctrl := New(Options{
		Config:     cfg,
		ConfigPath: filepath.Join(t.TempDir(), "config.toml"),
		Monitor:    mon,
		SaveConfig: func(path string, c *config.Config) error {
			saveCalls++
			return nil
		},
		SetAutoStart: func(enabled bool) error {
			autoCalls++
			return nil
		},
	})

	bad := ctrl.Config()
	bad.Listen.PollIntervalMS = 10
	bad.App.AutoStart = !cfg.App.AutoStart

	_, err := ctrl.ApplyConfig(bad)
	var applyErr *ApplyError
	if !errors.As(err, &applyErr) || applyErr.Stage != StageValidate {
		t.Fatalf("expected ApplyError(StageValidate), got %v", err)
	}
	if autoCalls != 0 || saveCalls != 0 || mon.calls != 0 {
		t.Fatalf("expected no side effects on validation failure, got auto=%d save=%d mon=%d", autoCalls, saveCalls, mon.calls)
	}
}

func TestControllerApplyConfigAutoStartFailureSkipsSave(t *testing.T) {
	cfg := config.Default()
	cfg.App.AutoStart = true
	mon := &spyMonitor{}
	var autoCalls []bool
	saveCalls := 0

	ctrl := New(Options{
		Config:     cfg,
		ConfigPath: filepath.Join(t.TempDir(), "config.toml"),
		Monitor:    mon,
		SaveConfig: func(path string, c *config.Config) error {
			saveCalls++
			return nil
		},
		SetAutoStart: func(enabled bool) error {
			autoCalls = append(autoCalls, enabled)
			return errors.New("registry denied")
		},
	})

	next := ctrl.Config()
	next.App.AutoStart = false

	_, err := ctrl.ApplyConfig(next)
	var applyErr *ApplyError
	if !errors.As(err, &applyErr) || applyErr.Stage != StageAutoStart {
		t.Fatalf("expected ApplyError(StageAutoStart), got %v", err)
	}
	if len(autoCalls) != 1 || autoCalls[0] != false {
		t.Fatalf("expected single SetAutoStart(false) call, got %v", autoCalls)
	}
	if saveCalls != 0 || mon.calls != 0 {
		t.Fatalf("expected no save or monitor update on autostart error, got save=%d mon=%d", saveCalls, mon.calls)
	}
	if !ctrl.Config().App.AutoStart {
		t.Fatal("expected authoritative AutoStart kept true after failure")
	}
}

func TestControllerApplyConfigSaveFailureRollsBackAutoStart(t *testing.T) {
	cfg := config.Default()
	cfg.App.AutoStart = true
	mon := &spyMonitor{}
	var autoCalls []bool

	ctrl := New(Options{
		Config:     cfg,
		ConfigPath: filepath.Join(t.TempDir(), "config.toml"),
		Monitor:    mon,
		SaveConfig: func(path string, c *config.Config) error {
			return errors.New("disk full")
		},
		SetAutoStart: func(enabled bool) error {
			autoCalls = append(autoCalls, enabled)
			return nil
		},
	})

	next := ctrl.Config()
	next.App.AutoStart = false

	_, err := ctrl.ApplyConfig(next)
	var applyErr *ApplyError
	if !errors.As(err, &applyErr) || applyErr.Stage != StageSave {
		t.Fatalf("expected ApplyError(StageSave), got %v", err)
	}
	if len(autoCalls) != 2 || autoCalls[0] != false || autoCalls[1] != true {
		t.Fatalf("expected SetAutoStart(false) then rollback SetAutoStart(true), got %v", autoCalls)
	}
	if !ctrl.Config().App.AutoStart {
		t.Fatal("expected authoritative AutoStart kept true after save failure")
	}
	if mon.calls != 0 {
		t.Fatalf("expected monitor not updated on save failure, got %d calls", mon.calls)
	}
}

func TestControllerSetDarkModePersistsAndUpdatesPolicies(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Default()
	cfg.App.MinimizeToTray = true
	cfg.App.StartMinimized = false
	mon := &spyMonitor{}

	ctrl := New(Options{
		Config:     cfg,
		ConfigPath: cfgPath,
		Monitor:    mon,
		SaveConfig: config.Save,
	})

	applied, err := ctrl.SetDarkMode(true)
	if err != nil {
		t.Fatalf("SetDarkMode failed: %v", err)
	}
	if !applied.App.DarkMode || !ctrl.Config().App.DarkMode {
		t.Fatal("expected dark mode persisted in authoritative config")
	}
	if !ctrl.MinimizeToTray() || ctrl.StartMinimized() {
		t.Fatalf("unexpected tray policies: minimize=%v startMin=%v", ctrl.MinimizeToTray(), ctrl.StartMinimized())
	}
	if mon.calls != 1 || !mon.lastCfg.App.DarkMode {
		t.Fatalf("expected monitor notified with dark_mode=true, got calls=%d", mon.calls)
	}

	reloaded, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if !reloaded.App.DarkMode {
		t.Fatal("expected dark_mode=true written to disk")
	}
}

func TestControllerOpenAndShutdownLifecycle(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config", "config.toml")
	cfg := config.Default()
	cfg.Logging.Dir = filepath.Join(tmp, "log")
	cfg.Listen.ReadPath = filepath.Join(tmp, "scanImg")
	cfg.Listen.BackPath = filepath.Join(tmp, "backImg")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatalf("seed config failed: %v", err)
	}
	ctrl, err := Open(cfgPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if ctrl.ConfigPath() != cfgPath {
		t.Fatalf("expected ConfigPath=%q, got %q", cfgPath, ctrl.ConfigPath())
	}
	if ctrl.Logger() == nil || ctrl.LogRing() == nil || ctrl.Manager() == nil || ctrl.Pipeline() == nil || ctrl.HTTP() == nil {
		t.Fatal("expected all runtime modules initialized by Open")
	}
	// Double Shutdown must be safe and idempotent.
	ctrl.Shutdown()
	ctrl.Shutdown()
}
