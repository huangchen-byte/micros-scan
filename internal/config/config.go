package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Config holds all configuration sections for Micros Scan.
type Config struct {
	Listen  ListenConfig  `toml:"listen"`
	QRCode  QRCodeConfig  `toml:"qrcode"`
	Barcode BarcodeConfig `toml:"barcode"`
	Worker  WorkerConfig  `toml:"worker"`
	HTTP    HTTPConfig    `toml:"http"`
	App     AppConfig     `toml:"app"`
	Logging LoggingConfig `toml:"logging"`
}

// ListenConfig controls directory polling, file stability checks, and remote upload.
type ListenConfig struct {
	UploadURL           string   `toml:"upload_url"`
	UploadHost          string   `toml:"upload_host"`
	UploadPort          int      `toml:"upload_port"`
	UploadPath          string   `toml:"upload_path"`
	RemoteSavePath      string   `toml:"remote_save_path"`
	ReadPath            string   `toml:"read_path"`
	BackPath            string   `toml:"back_path"`
	PollIntervalMS      int      `toml:"poll_interval_ms"`
	ScanExistingOnStart bool     `toml:"scan_existing_on_start"`
	StableCheckDelayMS  int      `toml:"stable_check_delay_ms"`
	StableCheckRetries  int      `toml:"stable_check_retries"`
	UploadRetryCount    int      `toml:"upload_retry_count"`
	ConnectTimeoutMS    int      `toml:"connect_timeout_ms"`
	ReadTimeoutMS       int      `toml:"read_timeout_ms"`
	AllowedExtensions   []string `toml:"allowed_extensions"`
}

// QRCodeConfig controls the WeChatQRCode CNN detector.
type QRCodeConfig struct {
	Enabled       bool   `toml:"enabled"`
	ModelDir      string `toml:"model_dir"`
	BridgeLibPath string `toml:"bridge_lib_path"`
}

// BarcodeConfig controls the ZXing 1D barcode fallback decoder.
type BarcodeConfig struct {
	Enabled   bool     `toml:"enabled"`
	X         int      `toml:"x"`
	Y         int      `toml:"y"`
	Width     int      `toml:"width"`
	Height    int      `toml:"height"`
	TryHarder bool     `toml:"try_harder"`
	Formats   []string `toml:"formats"`
}

// WorkerConfig controls the async processing worker pool.
type WorkerConfig struct {
	Concurrency     int `toml:"concurrency"`
	QueueSize       int `toml:"queue_size"`
	ShutdownWaitSec int `toml:"shutdown_wait_sec"`
}

// HTTPConfig controls the optional local ScanController-compatible HTTP debug server.
type HTTPConfig struct {
	Enabled     bool   `toml:"enabled"`
	Host        string `toml:"host"`
	Port        int    `toml:"port"`
	ContextPath string `toml:"context_path"`
	MaxFileMB   int    `toml:"max_file_mb"`
}

// AppConfig controls desktop application lifecycle behavior.
type AppConfig struct {
	AutoStartMonitor bool `toml:"auto_start_monitor"`
	MinimizeToTray   bool `toml:"minimize_to_tray"`
	DarkMode         bool `toml:"dark_mode"`
}

// LoggingConfig controls structured log output and file rotation.
type LoggingConfig struct {
	Dir        string `toml:"dir"`
	Level      string `toml:"level"`
	MaxSizeMB  int    `toml:"max_size_mb"`
	MaxAgeDays int    `toml:"max_age_days"`
}

func resolveBaseDir() string {
	if exe, err := os.Executable(); err == nil && strings.TrimSpace(exe) != "" {
		if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
			exe = resolved
		}
		exeDir := filepath.Dir(exe)
		if !isInsideTempDir(exeDir) {
			return exeDir
		}
	}
	if wd, err := os.Getwd(); err == nil && strings.TrimSpace(wd) != "" {
		return wd
	}
	return "."
}

func isInsideTempDir(dir string) bool {
	tmp := os.TempDir()
	if resolved, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = resolved
	}
	rel, err := filepath.Rel(filepath.Clean(tmp), filepath.Clean(dir))
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		rel = strings.ToLower(rel)
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// DefaultConfigDir returns the config folder beside the executable (<exeDir>/config).
func DefaultConfigDir() string {
	return filepath.Join(DefaultDataDir(), "config")
}

// DefaultConfigPath returns the configuration file path inside DefaultConfigDir.
func DefaultConfigPath() string {
	return filepath.Join(DefaultConfigDir(), "config.toml")
}

// DefaultDataDir returns the runtime data directory beside the executable
// (falling back to the current working directory under temporary go run/test binaries).
func DefaultDataDir() string {
	return resolveBaseDir()
}

// Default remote upload endpoint port, path, and server storage path.
const (
	DefaultUploadPort     = 9099
	DefaultUploadPath     = "/api/micros-biz-file/eletricDoc/scanCode"
	DefaultRemoteSavePath = "/home/lmode/files/uploadFiles"
)

// Default returns a Config populated with safe defaults.
func Default() *Config {
	dataDir := DefaultDataDir()
	configDir := DefaultConfigDir()
	return &Config{
		Listen: ListenConfig{
			UploadURL:           "",
			UploadHost:          "",
			UploadPort:          DefaultUploadPort,
			UploadPath:          DefaultUploadPath,
			RemoteSavePath:      DefaultRemoteSavePath,
			ReadPath:            filepath.Join(dataDir, "scanImg"),
			BackPath:            filepath.Join(dataDir, "backImg"),
			PollIntervalMS:      1000,
			ScanExistingOnStart: true,
			StableCheckDelayMS:  300,
			StableCheckRetries:  10,
			UploadRetryCount:    3,
			ConnectTimeoutMS:    1000,
			ReadTimeoutMS:       5000,
			AllowedExtensions:   []string{".jpg"},
		},
		QRCode: QRCodeConfig{
			Enabled:       true,
			ModelDir:      filepath.Join(configDir, "model"),
			BridgeLibPath: "",
		},
		Barcode: BarcodeConfig{
			Enabled:   true,
			X:         800,
			Y:         0,
			Width:     1200,
			Height:    600,
			TryHarder: true,
			Formats: []string{
				"CODE_128",
				"CODE_39",
				"CODE_93",
				"ITF",
				"EAN_13",
				"EAN_8",
				"UPC_A",
				"UPC_E",
			},
		},
		Worker: WorkerConfig{
			Concurrency:     2,
			QueueSize:       200,
			ShutdownWaitSec: 30,
		},
		HTTP: HTTPConfig{
			Enabled:     false,
			Host:        "127.0.0.1",
			Port:        51706,
			ContextPath: "/scan-config",
			MaxFileMB:   10,
		},
		App: AppConfig{
			AutoStartMonitor: true,
			MinimizeToTray:   true,
		},
		Logging: LoggingConfig{
			Dir:        filepath.Join(configDir, "log"),
			Level:      "info",
			MaxSizeMB:  100,
			MaxAgeDays: 30,
		},
	}
}

// Clone returns a deep copy of Config.
func (c *Config) Clone() *Config {
	if c == nil {
		return Default()
	}
	cp := *c
	cp.Listen.AllowedExtensions = append([]string(nil), c.Listen.AllowedExtensions...)
	cp.Barcode.Formats = append([]string(nil), c.Barcode.Formats...)
	return &cp
}

// applyDefaults fills missing zero values on optional structural fields.
func (c *Config) applyDefaults() {
	def := Default()
	if c.Listen.PollIntervalMS == 0 {
		c.Listen.PollIntervalMS = def.Listen.PollIntervalMS
	}
	if c.Listen.StableCheckDelayMS == 0 {
		c.Listen.StableCheckDelayMS = def.Listen.StableCheckDelayMS
	}
	if c.Listen.StableCheckRetries == 0 {
		c.Listen.StableCheckRetries = def.Listen.StableCheckRetries
	}
	if c.Listen.ConnectTimeoutMS == 0 {
		c.Listen.ConnectTimeoutMS = def.Listen.ConnectTimeoutMS
	}
	if c.Listen.ReadTimeoutMS == 0 {
		c.Listen.ReadTimeoutMS = def.Listen.ReadTimeoutMS
	}
	if len(c.Listen.AllowedExtensions) == 0 {
		c.Listen.AllowedExtensions = def.Listen.AllowedExtensions
	}
	if strings.TrimSpace(c.QRCode.ModelDir) == "" {
		c.QRCode.ModelDir = def.QRCode.ModelDir
	}
	if len(c.Barcode.Formats) == 0 {
		c.Barcode.Formats = def.Barcode.Formats
	}
	if c.Worker.Concurrency == 0 {
		c.Worker.Concurrency = def.Worker.Concurrency
	}
	if c.Worker.QueueSize == 0 {
		c.Worker.QueueSize = def.Worker.QueueSize
	}
	if c.Worker.ShutdownWaitSec == 0 {
		c.Worker.ShutdownWaitSec = def.Worker.ShutdownWaitSec
	}
	if strings.TrimSpace(c.HTTP.Host) == "" {
		c.HTTP.Host = def.HTTP.Host
	}
	if c.HTTP.Port == 0 {
		c.HTTP.Port = def.HTTP.Port
	}
	if strings.TrimSpace(c.HTTP.ContextPath) == "" {
		c.HTTP.ContextPath = def.HTTP.ContextPath
	}
	if !strings.HasPrefix(c.HTTP.ContextPath, "/") {
		c.HTTP.ContextPath = "/" + c.HTTP.ContextPath
	}
	if c.HTTP.MaxFileMB == 0 {
		c.HTTP.MaxFileMB = def.HTTP.MaxFileMB
	}
	if strings.TrimSpace(c.Logging.Dir) == "" {
		c.Logging.Dir = def.Logging.Dir
	}
	if strings.TrimSpace(c.Logging.Level) == "" {
		c.Logging.Level = def.Logging.Level
	}
	if c.Logging.MaxSizeMB == 0 {
		c.Logging.MaxSizeMB = def.Logging.MaxSizeMB
	}
	if c.Logging.MaxAgeDays == 0 {
		c.Logging.MaxAgeDays = def.Logging.MaxAgeDays
	}
	_ = c.Listen.SyncUploadFields()
}

// BuildUploadURL assembles an HTTP/HTTPS upload URL from host/IP, port, and path.
func BuildUploadURL(host string, port int, path string) (string, error) {
	h := strings.TrimSpace(host)
	p := strings.TrimSpace(path)

	if port < 0 || port > 65535 {
		return "", fmt.Errorf("listen.upload_port must be between 0 and 65535, got %d", port)
	}
	if h == "" {
		return "", nil
	}

	scheme := "http"
	lower := strings.ToLower(h)
	switch {
	case strings.HasPrefix(lower, "http://"):
		h = h[len("http://"):]
	case strings.HasPrefix(lower, "https://"):
		scheme = "https"
		h = h[len("https://"):]
	case strings.Contains(h, "://"):
		return "", fmt.Errorf("listen.upload_host (upload_url) must use http or https: %q", host)
	}

	h = strings.TrimRight(h, "/")
	if h == "" || strings.ContainsAny(h, " \t\r\n/?#") {
		return "", fmt.Errorf("listen.upload_host must be a valid host or IP: %q", host)
	}

	var authority string
	if port > 0 {
		bare := strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
		if strings.Count(bare, ":") == 1 {
			return "", fmt.Errorf("listen.upload_host 不应包含端口，请在端口栏填写: %q", host)
		}
		authority = net.JoinHostPort(bare, strconv.Itoa(port))
	} else if strings.Count(h, ":") >= 2 && !strings.HasPrefix(h, "[") {
		authority = "[" + h + "]"
	} else {
		authority = h
	}

	if p != "" && !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	raw := scheme + "://" + authority + p
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("listen.upload_url must be a valid http/https URL: %q", raw)
	}
	return raw, nil
}

// SplitUploadURL splits a full upload URL into host (with https:// prefix when HTTPS),
// port (0 if omitted), and path/query.
func SplitUploadURL(raw string) (host string, port int, path string, ok bool) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", 0, "", true
	}
	parsed, err := url.Parse(u)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", 0, "", false
	}
	host = parsed.Hostname()
	if host == "" {
		return "", 0, "", false
	}
	if parsed.Scheme == "https" {
		host = "https://" + host
	}
	if portStr := parsed.Port(); portStr != "" {
		p, perr := strconv.Atoi(portStr)
		if perr != nil || p < 1 || p > 65535 {
			return "", 0, "", false
		}
		port = p
	}
	path = parsed.RequestURI()
	if path == "/" && !strings.HasSuffix(u, "/") {
		path = ""
	}
	return host, port, path, true
}

// SyncUploadFields keeps UploadURL and the three segmented upload fields synchronized.
func (l *ListenConfig) SyncUploadFields() error {
	l.UploadHost = strings.TrimSpace(l.UploadHost)
	l.UploadPath = strings.TrimSpace(l.UploadPath)
	l.UploadURL = strings.TrimSpace(l.UploadURL)

	if l.UploadPort < 0 || l.UploadPort > 65535 {
		return fmt.Errorf("listen.upload_port must be between 0 and 65535, got %d", l.UploadPort)
	}
	if l.UploadHost != "" {
		u, err := BuildUploadURL(l.UploadHost, l.UploadPort, l.UploadPath)
		if err != nil {
			return err
		}
		l.UploadURL = u
		return nil
	}
	if l.UploadURL != "" {
		h, p, pth, ok := SplitUploadURL(l.UploadURL)
		if !ok {
			return fmt.Errorf("listen.upload_url must be a valid http/https URL: %q", l.UploadURL)
		}
		l.UploadHost = h
		l.UploadPort = p
		l.UploadPath = pth
		u, err := BuildUploadURL(h, p, pth)
		if err != nil {
			return err
		}
		l.UploadURL = u
		return nil
	}
	l.UploadURL = ""
	return nil
}

// EffectiveUploadURL returns the assembled remote upload URL.
func (l ListenConfig) EffectiveUploadURL() string {
	cp := l
	if err := cp.SyncUploadFields(); err == nil {
		return cp.UploadURL
	}
	return strings.TrimSpace(l.UploadURL)
}

// Validate verifies all configuration fields are within valid bounds.
func (c *Config) Validate() error {
	if c == nil {
		return errors.New("config is nil")
	}
	if err := c.Listen.SyncUploadFields(); err != nil {
		return err
	}
	if c.Listen.PollIntervalMS < 100 {
		return fmt.Errorf("listen.poll_interval_ms must be >= 100, got %d", c.Listen.PollIntervalMS)
	}
	if c.Listen.StableCheckDelayMS < 0 {
		return fmt.Errorf("listen.stable_check_delay_ms must be >= 0, got %d", c.Listen.StableCheckDelayMS)
	}
	if c.Listen.StableCheckRetries < 0 {
		return fmt.Errorf("listen.stable_check_retries must be >= 0, got %d", c.Listen.StableCheckRetries)
	}
	if c.Listen.UploadRetryCount < 0 {
		return fmt.Errorf("listen.upload_retry_count must be >= 0, got %d", c.Listen.UploadRetryCount)
	}
	if c.Listen.ConnectTimeoutMS <= 0 {
		return fmt.Errorf("listen.connect_timeout_ms must be > 0, got %d", c.Listen.ConnectTimeoutMS)
	}
	if c.Listen.ReadTimeoutMS <= 0 {
		return fmt.Errorf("listen.read_timeout_ms must be > 0, got %d", c.Listen.ReadTimeoutMS)
	}
	if c.Barcode.X < 0 || c.Barcode.Y < 0 || c.Barcode.Width < 0 || c.Barcode.Height < 0 {
		return errors.New("barcode crop dimensions (x, y, width, height) must be >= 0")
	}
	if c.Worker.Concurrency <= 0 {
		return fmt.Errorf("worker.concurrency must be > 0, got %d", c.Worker.Concurrency)
	}
	if c.Worker.QueueSize <= 0 {
		return fmt.Errorf("worker.queue_size must be > 0, got %d", c.Worker.QueueSize)
	}
	if c.Worker.ShutdownWaitSec < 0 {
		return fmt.Errorf("worker.shutdown_wait_sec must be >= 0, got %d", c.Worker.ShutdownWaitSec)
	}
	if c.HTTP.Port < 1 || c.HTTP.Port > 65535 {
		return fmt.Errorf("http.port must be between 1 and 65535, got %d", c.HTTP.Port)
	}
	if c.HTTP.MaxFileMB <= 0 {
		return fmt.Errorf("http.max_file_mb must be > 0, got %d", c.HTTP.MaxFileMB)
	}
	switch strings.ToLower(strings.TrimSpace(c.Logging.Level)) {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("logging.level must be debug/info/warn/error, got %q", c.Logging.Level)
	}
	if c.Logging.MaxSizeMB <= 0 {
		return fmt.Errorf("logging.max_size_mb must be > 0, got %d", c.Logging.MaxSizeMB)
	}
	if c.Logging.MaxAgeDays < 0 {
		return fmt.Errorf("logging.max_age_days must be >= 0, got %d", c.Logging.MaxAgeDays)
	}
	return nil
}

// ValidateForMonitor validates fields required to run directory monitoring & upload.
func (c *Config) ValidateForMonitor() error {
	if err := c.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(c.Listen.ReadPath) == "" {
		return errors.New("监听目录 (listen.read_path) 不能为空")
	}
	if strings.TrimSpace(c.Listen.EffectiveUploadURL()) == "" {
		return errors.New("远程上传地址 (IP / 端口 / 路径) 不能为空")
	}
	return nil
}

// EnsureRuntimeDirs creates the config, log, model, listen, and backup directories if missing.
func (c *Config) EnsureRuntimeDirs(configPath string) error {
	if c == nil {
		return errors.New("config is nil")
	}
	dirs := make([]string, 0, 5)
	if cfgDir := strings.TrimSpace(configPath); cfgDir != "" {
		dirs = append(dirs, filepath.Dir(cfgDir))
	}
	dirs = append(dirs, c.Logging.Dir, c.QRCode.ModelDir, c.Listen.ReadPath, c.Listen.BackPath)
	for _, dir := range dirs {
		trimmed := strings.TrimSpace(dir)
		if trimmed == "" {
			continue
		}
		if err := os.MkdirAll(trimmed, 0o755); err != nil {
			return fmt.Errorf("create directory %s: %w", trimmed, err)
		}
	}
	return nil
}

// Load reads a TOML config file from path (or DefaultConfigPath if empty).
// If the file does not exist yet, it creates the parent directories and writes Default().
func Load(path string) (*Config, string, error) {
	resolved := strings.TrimSpace(path)
	if resolved == "" {
		resolved = DefaultConfigPath()
	}

	data, err := os.ReadFile(resolved)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg := Default()
			if saveErr := Save(resolved, cfg); saveErr != nil {
				return nil, resolved, fmt.Errorf("create default config %s: %w", resolved, saveErr)
			}
			return cfg, resolved, nil
		}
		return nil, resolved, fmt.Errorf("read config %s: %w", resolved, err)
	}

	cfg := Default()
	if err := toml.Unmarshal(data, cfg); err != nil {
		return nil, resolved, fmt.Errorf("parse config %s: %w", resolved, err)
	}
	cfg.applyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, resolved, fmt.Errorf("validate config %s: %w", resolved, err)
	}
	return cfg, resolved, nil
}

// Save validates cfg and writes it atomically as TOML to path.
func Save(path string, cfg *Config) error {
	if strings.TrimSpace(path) == "" {
		path = DefaultConfigPath()
	}
	cp := cfg.Clone()
	cp.applyDefaults()
	if err := cp.Validate(); err != nil {
		return err
	}

	raw, err := toml.Marshal(cp)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create config dir %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, "config-*.toml.tmp")
	if err != nil {
		return fmt.Errorf("create temp config file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(raw); err != nil {
		cleanup()
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temp config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temp config: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("replace config %s: %w", path, err)
	}
	return nil
}
