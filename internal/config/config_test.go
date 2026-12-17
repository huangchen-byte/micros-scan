package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadCreatesDefaultAndRoundTrips(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "nested", "config.toml")

	cfg, resolved, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load default failed: %v", err)
	}
	if resolved != cfgPath {
		t.Fatalf("expected resolved path %q, got %q", cfgPath, resolved)
	}
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("expected config file created on disk: %v", err)
	}
	if cfg.Listen.PollIntervalMS != 1000 || cfg.Worker.Concurrency != 2 || cfg.HTTP.Port != 51706 {
		t.Fatalf("unexpected defaults: poll=%d concurrency=%d port=%d", cfg.Listen.PollIntervalMS, cfg.Worker.Concurrency, cfg.HTTP.Port)
	}
	if len(cfg.Listen.AllowedExtensions) != 1 || cfg.Listen.AllowedExtensions[0] != ".jpg" {
		t.Fatalf("unexpected default allowed_extensions: %v", cfg.Listen.AllowedExtensions)
	}
	if cfg.Listen.UploadPort != DefaultUploadPort || cfg.Listen.UploadPath != DefaultUploadPath {
		t.Fatalf("unexpected upload defaults: port=%d path=%q", cfg.Listen.UploadPort, cfg.Listen.UploadPath)
	}
	if !cfg.App.AutoStart || !cfg.App.StartMinimized || !cfg.App.MinimizeToTray {
		t.Fatalf("unexpected app defaults: auto_start=%v start_minimized=%v minimize_to_tray=%v",
			cfg.App.AutoStart, cfg.App.StartMinimized, cfg.App.MinimizeToTray)
	}

	cfg.Listen.ReadPath = filepath.Join(dir, "watch")
	cfg.Listen.UploadURL = "http://127.0.0.1:8080/upload"
	cfg.Listen.UploadRetryCount = 5
	cfg.HTTP.Enabled = true
	cfg.App.AutoStart = false
	cfg.App.StartMinimized = false
	if err := Save(cfgPath, cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	reloaded, _, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Reload failed: %v", err)
	}
	if reloaded.Listen.ReadPath != cfg.Listen.ReadPath ||
		reloaded.Listen.UploadURL != cfg.Listen.UploadURL ||
		reloaded.Listen.UploadRetryCount != 5 ||
		!reloaded.HTTP.Enabled ||
		reloaded.App.AutoStart ||
		reloaded.App.StartMinimized {
		t.Fatalf("roundtrip mismatch: %+v", reloaded)
	}
}

func TestLoadLegacyConfigDefaultsAutoStartEnabled(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "legacy.toml")
	legacyTOML := "[app]\nminimize_to_tray = false\n"
	if err := os.WriteFile(cfgPath, []byte(legacyTOML), 0o644); err != nil {
		t.Fatalf("write legacy config failed: %v", err)
	}

	cfg, _, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load legacy config failed: %v", err)
	}
	if !cfg.App.AutoStart || !cfg.App.StartMinimized {
		t.Fatalf("expected missing autostart fields to default to true, got auto_start=%v start_minimized=%v",
			cfg.App.AutoStart, cfg.App.StartMinimized)
	}
	if cfg.App.MinimizeToTray {
		t.Fatal("expected explicit minimize_to_tray = false to be preserved")
	}
}

func TestValidateRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{
			name:   "invalid url scheme",
			mutate: func(c *Config) { c.Listen.UploadURL = "ftp://example.com/upload" },
			want:   "upload_url",
		},
		{
			name:   "poll interval too small",
			mutate: func(c *Config) { c.Listen.PollIntervalMS = 50 },
			want:   "poll_interval_ms",
		},
		{
			name:   "negative retry count",
			mutate: func(c *Config) { c.Listen.UploadRetryCount = -1 },
			want:   "upload_retry_count",
		},
		{
			name:   "invalid port",
			mutate: func(c *Config) { c.HTTP.Port = 70000 },
			want:   "http.port",
		},
		{
			name:   "invalid log level",
			mutate: func(c *Config) { c.Logging.Level = "verbose" },
			want:   "logging.level",
		},
		{
			name:   "negative crop",
			mutate: func(c *Config) { c.Barcode.X = -10 },
			want:   "barcode crop",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Default()
			tc.mutate(cfg)
			err := cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestValidateForMonitorRequiresReadPathAndURL(t *testing.T) {
	cfg := Default()
	cfg.Listen.ReadPath = ""
	if err := cfg.ValidateForMonitor(); err == nil {
		t.Fatal("expected error when read_path is empty")
	}
	cfg.Listen.ReadPath = "C:\\scan"
	if err := cfg.ValidateForMonitor(); err == nil {
		t.Fatal("expected error when upload_url / upload_host is empty")
	}
	cfg.Listen.UploadHost = "192.168.21.223"
	if got := cfg.Listen.EffectiveUploadURL(); got != "http://192.168.21.223:9099/api/micros-biz-file/eletricDoc/scanCode" {
		t.Fatalf("expected default port/path assembled URL, got %q", got)
	}
	cfg.Listen.UploadHost = "127.0.0.1"
	cfg.Listen.UploadPort = 9000
	cfg.Listen.UploadPath = "/api"
	if err := cfg.ValidateForMonitor(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := cfg.Listen.EffectiveUploadURL(); got != "http://127.0.0.1:9000/api" {
		t.Fatalf("expected assembled upload URL %q, got %q", "http://127.0.0.1:9000/api", got)
	}
}

func TestDefaultPathsUseBaseDirNotUserAppData(t *testing.T) {
	base := DefaultDataDir()
	if base == "" {
		t.Fatal("DefaultDataDir returned empty string")
	}
	wantCfgDir := filepath.Join(base, "config")
	if DefaultConfigDir() != wantCfgDir {
		t.Fatalf("expected DefaultConfigDir %q, got %q", wantCfgDir, DefaultConfigDir())
	}
	wantCfgPath := filepath.Join(wantCfgDir, "config.toml")
	if DefaultConfigPath() != wantCfgPath {
		t.Fatalf("expected DefaultConfigPath %q, got %q", wantCfgPath, DefaultConfigPath())
	}
	cfg := Default()
	if cfg.Logging.Dir != filepath.Join(wantCfgDir, "log") {
		t.Fatalf("expected Logging.Dir under %q, got %q", wantCfgDir, cfg.Logging.Dir)
	}
	if cfg.Listen.ReadPath != filepath.Join(base, "scanImg") {
		t.Fatalf("expected ReadPath under %q, got %q", base, cfg.Listen.ReadPath)
	}
	if cfg.Listen.BackPath != filepath.Join(base, "backImg") {
		t.Fatalf("expected BackPath under %q, got %q", base, cfg.Listen.BackPath)
	}
	if userCfg, err := os.UserConfigDir(); err == nil && userCfg != "" {
		if strings.HasPrefix(strings.ToLower(DefaultConfigPath()), strings.ToLower(filepath.Join(userCfg, "micros-scan"))) {
			t.Fatalf("DefaultConfigPath should not point to UserConfigDir: %q", DefaultConfigPath())
		}
	}
	if userCache, err := os.UserCacheDir(); err == nil && userCache != "" {
		if strings.HasPrefix(strings.ToLower(cfg.Logging.Dir), strings.ToLower(filepath.Join(userCache, "micros-scan"))) {
			t.Fatalf("Logging.Dir should not point to UserCacheDir: %q", cfg.Logging.Dir)
		}
	}
}

func TestEnsureRuntimeDirsCreatesAllDefaultFolders(t *testing.T) {
	base := t.TempDir()
	cfgDir := filepath.Join(base, "config")
	cfgPath := filepath.Join(cfgDir, "config.toml")

	cfg := Default()
	cfg.Logging.Dir = filepath.Join(cfgDir, "log")
	cfg.Listen.ReadPath = filepath.Join(base, "scanImg")
	cfg.Listen.BackPath = filepath.Join(base, "backImg")

	if err := cfg.EnsureRuntimeDirs(cfgPath); err != nil {
		t.Fatalf("EnsureRuntimeDirs failed: %v", err)
	}

	for _, dir := range []string{cfgDir, cfg.Logging.Dir, cfg.Listen.ReadPath, cfg.Listen.BackPath} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("expected directory %q created: %v", dir, err)
		}
		if !info.IsDir() {
			t.Fatalf("expected %q to be a directory", dir)
		}
	}
}

func TestUploadURLThreeSegmentBuildSplitAndRoundTrip(t *testing.T) {
	u, err := BuildUploadURL("192.168.21.223", 9099, "api/micros-biz-file/eletricDoc/scanCode")
	if err != nil {
		t.Fatalf("BuildUploadURL failed: %v", err)
	}
	if u != "http://192.168.21.223:9099/api/micros-biz-file/eletricDoc/scanCode" {
		t.Fatalf("unexpected built URL: %q", u)
	}

	uHTTPS, err := BuildUploadURL("https://scan.example.com", 0, "/upload")
	if err != nil {
		t.Fatalf("BuildUploadURL https failed: %v", err)
	}
	if uHTTPS != "https://scan.example.com/upload" {
		t.Fatalf("unexpected https URL: %q", uHTTPS)
	}

	if _, err := BuildUploadURL("127.0.0.1:8080", 9099, "/api"); err == nil {
		t.Fatal("expected error when host already contains port alongside upload_port")
	}
	if _, err := BuildUploadURL("127.0.0.1", 70000, "/api"); err == nil {
		t.Fatal("expected error for out-of-range port")
	}

	// Legacy TOML containing only upload_url should split into 3 segments on Load.
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	legacyTOML := "[listen]\nupload_url = \"https://10.0.0.5:8443/v1/scan\"\nread_path = \"C:\\\\scanImg\"\n"
	if err := os.WriteFile(cfgPath, []byte(legacyTOML), 0o644); err != nil {
		t.Fatal(err)
	}

	loaded, _, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load legacy config failed: %v", err)
	}
	if loaded.Listen.UploadHost != "https://10.0.0.5" || loaded.Listen.UploadPort != 8443 || loaded.Listen.UploadPath != "/v1/scan" {
		t.Fatalf("unexpected split fields: host=%q port=%d path=%q", loaded.Listen.UploadHost, loaded.Listen.UploadPort, loaded.Listen.UploadPath)
	}
	if loaded.Listen.EffectiveUploadURL() != "https://10.0.0.5:8443/v1/scan" {
		t.Fatalf("unexpected EffectiveUploadURL: %q", loaded.Listen.EffectiveUploadURL())
	}

	// Modify segmented fields, save, and reload.
	loaded.Listen.UploadHost = "192.168.1.50"
	loaded.Listen.UploadPort = 9099
	loaded.Listen.UploadPath = "/scan/upload"
	if err := Save(cfgPath, loaded); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	reloaded, _, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Reload failed: %v", err)
	}
	if reloaded.Listen.UploadHost != "192.168.1.50" ||
		reloaded.Listen.UploadPort != 9099 ||
		reloaded.Listen.UploadPath != "/scan/upload" ||
		reloaded.Listen.UploadURL != "http://192.168.1.50:9099/scan/upload" {
		t.Fatalf("unexpected reloaded listen config: %+v", reloaded.Listen)
	}
}
