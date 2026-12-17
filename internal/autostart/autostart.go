package autostart

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vivaui/viva/app"
)

const (
	// AppID is the stable OS autostart entry identifier matching viva.toml [app].id.
	AppID = "dev.micros.scan"
	// AppName is the display name shown in OS startup lists.
	AppName = "Micros Scan"
	// FlagAutostart is passed when the OS launches the app at user login.
	FlagAutostart = "--autostart"
)

// Manager synchronizes the OS launch-at-login entry via Viva's native autostart API.
type Manager struct {
	executable func() (string, error)
	set        func(entry app.Autostart, enabled bool) error
	tempDir    func() string
}

// NewManager returns a Manager backed by Viva's native OS autostart integration.
func NewManager() *Manager {
	return &Manager{
		executable: os.Executable,
		set:        app.SetAutostart,
		tempDir:    os.TempDir,
	}
}

// BuildArgs builds the CLI arguments registered in the OS autostart command.
func BuildArgs(customConfigPath string) []string {
	args := []string{FlagAutostart}
	trimmed := strings.TrimSpace(customConfigPath)
	if trimmed == "" {
		return args
	}
	if abs, err := filepath.Abs(trimmed); err == nil {
		trimmed = abs
	}
	return append(args, "--config", trimmed)
}

// IsTemporaryExecutable reports whether the current process binary resides in the OS temp directory
// (e.g. go run, go test, or go tool viva dev).
func (m *Manager) IsTemporaryExecutable() bool {
	if m == nil || m.executable == nil || m.tempDir == nil {
		return false
	}
	exe, err := m.executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return false
	}
	exeDir := resolveExistingPath(filepath.Dir(exe))
	tmp := resolveExistingPath(m.tempDir())
	rel, err := filepath.Rel(filepath.Clean(tmp), filepath.Clean(exeDir))
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		rel = strings.ToLower(rel)
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// resolveExistingPath resolves symlinks and Windows 8.3 short path segments
// by walking up to the nearest existing ancestor when the leaf does not exist yet.
func resolveExistingPath(p string) string {
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return resolved
	}
	var tail []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return resolved
		}
	}
}

// SyncOnStartup synchronizes the OS autostart entry on desktop startup.
// It skips writing when running from a temporary executable to avoid polluting host startup entries during development.
func (m *Manager) SyncOnStartup(enabled bool, customConfigPath string) (skipped bool, err error) {
	if m.IsTemporaryExecutable() {
		return true, nil
	}
	return false, m.Apply(enabled, customConfigPath)
}

// Apply enables or disables the OS autostart entry immediately.
func (m *Manager) Apply(enabled bool, customConfigPath string) error {
	if m == nil || m.set == nil {
		return nil
	}
	entry := app.Autostart{
		ID:   AppID,
		Name: AppName,
		Args: BuildArgs(customConfigPath),
	}
	if err := m.set(entry, enabled); err != nil {
		if errors.Is(err, app.ErrAutostartUnsupported) {
			return fmt.Errorf("当前系统环境不支持开机自动启动: %w", err)
		}
		return err
	}
	return nil
}
