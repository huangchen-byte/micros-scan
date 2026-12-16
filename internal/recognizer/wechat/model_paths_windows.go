//go:build windows

package wechat

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

const maxSafeASCIIPathLen = 240

func isSafeASCIIPath(p string) bool {
	if p == "" || len(p) >= maxSafeASCIIPathLen {
		return false
	}
	for i := 0; i < len(p); i++ {
		b := p[i]
		if b < 0x20 || b >= 0x7f {
			return false
		}
	}
	return true
}

func isSafeASCIIModelPaths(paths [4]string) bool {
	for _, p := range paths {
		if !isSafeASCIIPath(p) {
			return false
		}
	}
	return true
}

func needsASCIIModelPathFallback(paths [4]string) bool {
	return !isSafeASCIIModelPaths(paths)
}

func addWin32LongPathPrefix(p string) string {
	clean := filepath.Clean(p)
	if strings.HasPrefix(clean, `\\?\`) || strings.HasPrefix(clean, `\\.\`) {
		return clean
	}
	if strings.HasPrefix(clean, `\\`) {
		return `\\?\UNC\` + clean[2:]
	}
	if len(clean) >= 3 && clean[1] == ':' && clean[2] == '\\' {
		return `\\?\` + clean
	}
	return clean
}

func stripWin32LongPathPrefix(p string) string {
	if len(p) >= 8 && strings.EqualFold(p[:8], `\\?\UNC\`) {
		return `\\` + p[8:]
	}
	if strings.HasPrefix(p, `\\?\`) {
		return p[4:]
	}
	return p
}

func toShortPathWindows(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("empty path")
	}
	ext := addWin32LongPathPrefix(path)
	ptr, err := windows.UTF16PtrFromString(ext)
	if err != nil {
		return "", err
	}
	n, err := windows.GetShortPathName(ptr, nil, 0)
	if err != nil || n == 0 {
		return "", fmt.Errorf("GetShortPathName size %s: %w", path, err)
	}
	buf := make([]uint16, n)
	copied, err := windows.GetShortPathName(ptr, &buf[0], n)
	if err != nil || copied == 0 || copied >= n {
		return "", fmt.Errorf("GetShortPathName copy %s: %w", path, err)
	}
	return stripWin32LongPathPrefix(windows.UTF16ToString(buf[:copied])), nil
}

// resolveShortASCIIModelPaths attempts to convert non-ASCII or long Windows model
// paths into pure-ASCII 8.3 short paths without copying files when the volume supports 8.3 names.
func resolveShortASCIIModelPaths(paths [4]string) [4]string {
	if isSafeASCIIModelPaths(paths) {
		return paths
	}
	var resolved [4]string
	for i, p := range paths {
		if isSafeASCIIPath(p) {
			resolved[i] = p
			continue
		}
		short, err := toShortPathWindows(p)
		if err != nil || !isSafeASCIIPath(short) {
			return paths
		}
		info, statErr := os.Stat(short)
		if statErr != nil || info.IsDir() {
			return paths
		}
		resolved[i] = short
	}
	return resolved
}

func asciiBaseCandidate(dir string) string {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return ""
	}
	clean := filepath.Clean(trimmed)
	if isSafeASCIIPath(clean) && len(clean) < 180 {
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			return clean
		}
	}
	if short, err := toShortPathWindows(clean); err == nil && isSafeASCIIPath(short) && len(short) < 180 {
		if info, statErr := os.Stat(short); statErr == nil && info.IsDir() {
			return short
		}
	}
	return ""
}

func asciiFallbackBaseDirs() []string {
	sysDrive := strings.TrimSpace(os.Getenv("SystemDrive"))
	if sysDrive == "" {
		sysDrive = "C:"
	}
	raw := []string{
		os.TempDir(),
		os.Getenv("ProgramData"),
		os.Getenv("PUBLIC"),
		sysDrive + `\ProgramData`,
		sysDrive + `\Users\Public`,
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, candidate := range raw {
		asciiDir := asciiBaseCandidate(candidate)
		if asciiDir == "" {
			continue
		}
		key := strings.ToLower(asciiDir)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, asciiDir)
	}
	return out
}

func stageModelsIntoDir(baseDir, tag string, contents [4][]byte) ([4]string, error) {
	var staged [4]string
	targetDir := filepath.Join(baseDir, "micros-scan", "model-cache", tag)
	for i, name := range modelFileNames {
		dest := filepath.Join(targetDir, name)
		if !isSafeASCIIPath(dest) {
			return staged, fmt.Errorf("candidate path %q exceeds safe ASCII bounds", dest)
		}
		staged[i] = dest
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return staged, err
	}
	for i, dest := range staged {
		want := contents[i]
		if info, err := os.Stat(dest); err == nil && !info.IsDir() && info.Size() == int64(len(want)) {
			continue
		}
		if err := os.WriteFile(dest, want, 0o644); err != nil {
			return staged, err
		}
	}
	return staged, nil
}

// stageASCIIFallbackModelPaths mirrors the 4 model files from srcPaths into a
// pure-ASCII cache directory when Win32 narrow-char OpenCV APIs cannot open srcPaths directly.
func stageASCIIFallbackModelPaths(srcPaths [4]string) ([4]string, bool, error) {
	var zero [4]string
	var contents [4][]byte
	hasher := sha256.New()
	for i, p := range srcPaths {
		data, err := os.ReadFile(p)
		if err != nil {
			return zero, false, fmt.Errorf("read model %s: %w", p, err)
		}
		contents[i] = data
		_, _ = hasher.Write(data)
		_, _ = hasher.Write([]byte{0})
	}
	sum := hasher.Sum(nil)
	tag := hex.EncodeToString(sum[:8])

	bases := asciiFallbackBaseDirs()
	if len(bases) == 0 {
		return zero, false, fmt.Errorf("no pure-ASCII writable base directory available")
	}

	var lastErr error
	for _, base := range bases {
		staged, err := stageModelsIntoDir(base, tag, contents)
		if err == nil {
			return staged, true, nil
		}
		lastErr = err
	}
	return zero, false, fmt.Errorf("stage models to ASCII fallback dir: %w", lastErr)
}
