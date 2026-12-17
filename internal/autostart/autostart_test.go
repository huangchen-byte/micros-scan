package autostart

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
)

func TestBuildArgs(t *testing.T) {
	if got := BuildArgs(""); !reflect.DeepEqual(got, []string{FlagAutostart}) {
		t.Fatalf("BuildArgs(\"\") = %v, want [%s]", got, FlagAutostart)
	}
	if got := BuildArgs("   "); !reflect.DeepEqual(got, []string{FlagAutostart}) {
		t.Fatalf("BuildArgs(spaces) = %v, want [%s]", got, FlagAutostart)
	}

	rel := filepath.Join("config", "custom.toml")
	wantAbs, err := filepath.Abs(rel)
	if err != nil {
		t.Fatalf("filepath.Abs failed: %v", err)
	}
	got := BuildArgs(rel)
	want := []string{FlagAutostart, "--config", wantAbs}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("BuildArgs(%q) = %v, want %v", rel, got, want)
	}
}

func TestSyncOnStartupSkipsTemporaryExecutable(t *testing.T) {
	tmpRoot := t.TempDir()
	exeDir := filepath.Join(tmpRoot, "go-build123")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatalf("mkdir temp exe dir failed: %v", err)
	}
	existingExe := filepath.Join(exeDir, "micros-scan.exe")
	if err := os.WriteFile(existingExe, []byte("stub"), 0o644); err != nil {
		t.Fatalf("write stub exe failed: %v", err)
	}

	cases := []struct {
		name    string
		exePath string
	}{
		{name: "existing executable in temp dir", exePath: existingExe},
		{name: "non-existent nested executable in temp dir", exePath: filepath.Join(tmpRoot, "missing-dir", "micros-scan.exe")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			mgr := &Manager{
				executable: func() (string, error) {
					return tc.exePath, nil
				},
				tempDir: func() string { return tmpRoot },
				set: func(entry app.Autostart, enabled bool) error {
					called = true
					return nil
				},
			}

			skipped, err := mgr.SyncOnStartup(true, "")
			if err != nil {
				t.Fatalf("SyncOnStartup unexpected error: %v", err)
			}
			if !skipped {
				t.Fatal("expected SyncOnStartup to skip temporary executable")
			}
			if called {
				t.Fatal("expected OS autostart setter not to be called for temporary executable")
			}
		})
	}
}

func TestSyncOnStartupAppliesForInstalledExecutable(t *testing.T) {
	tmpRoot := t.TempDir()
	installRoot := t.TempDir()
	customCfg := filepath.Join(installRoot, "custom.toml")

	var gotEntry app.Autostart
	var gotEnabled bool
	called := false
	mgr := &Manager{
		executable: func() (string, error) {
			return filepath.Join(installRoot, "micros-scan.exe"), nil
		},
		tempDir: func() string { return tmpRoot },
		set: func(entry app.Autostart, enabled bool) error {
			called = true
			gotEntry = entry
			gotEnabled = enabled
			return nil
		},
	}

	skipped, err := mgr.SyncOnStartup(true, customCfg)
	if err != nil {
		t.Fatalf("SyncOnStartup unexpected error: %v", err)
	}
	if skipped {
		t.Fatal("expected SyncOnStartup not to skip non-temp executable")
	}
	if !called {
		t.Fatal("expected OS autostart setter to be called")
	}
	if gotEntry.ID != AppID || gotEntry.Name != AppName || !gotEnabled {
		t.Fatalf("unexpected entry/enabled: %+v enabled=%v", gotEntry, gotEnabled)
	}
	wantArgs := []string{FlagAutostart, "--config", customCfg}
	if !reflect.DeepEqual(gotEntry.Args, wantArgs) {
		t.Fatalf("unexpected args: got %v, want %v", gotEntry.Args, wantArgs)
	}
}

func TestApplyWrapsUnsupportedError(t *testing.T) {
	mgr := &Manager{
		set: func(entry app.Autostart, enabled bool) error {
			return app.ErrAutostartUnsupported
		},
	}

	err := mgr.Apply(true, "")
	if err == nil {
		t.Fatal("expected error when autostart is unsupported")
	}
	if !errors.Is(err, app.ErrAutostartUnsupported) {
		t.Fatalf("expected error wrapping ErrAutostartUnsupported, got %v", err)
	}
	if !strings.Contains(err.Error(), "当前系统环境不支持开机自动启动") {
		t.Fatalf("expected friendly Chinese message, got %q", err.Error())
	}
}
