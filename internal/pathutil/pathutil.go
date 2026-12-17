package pathutil

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ResolveExistingPath resolves symlinks and Windows 8.3 short path segments
// by walking up to the nearest existing ancestor when the leaf does not exist yet.
func ResolveExistingPath(p string) string {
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

// IsInsideDir reports whether targetDir is equal to or nested inside baseDir,
// normalizing symlinks and Windows 8.3 short path segments on both sides.
func IsInsideDir(targetDir, baseDir string) bool {
	if strings.TrimSpace(targetDir) == "" || strings.TrimSpace(baseDir) == "" {
		return false
	}
	resolvedTarget := ResolveExistingPath(targetDir)
	resolvedBase := ResolveExistingPath(baseDir)
	rel, err := filepath.Rel(filepath.Clean(resolvedBase), filepath.Clean(resolvedTarget))
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		rel = strings.ToLower(rel)
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// IsInsideTempDir reports whether dir resides inside the OS temporary directory.
func IsInsideTempDir(dir string) bool {
	return IsInsideDir(dir, os.TempDir())
}
