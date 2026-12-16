package wechat

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed models/detect.prototxt models/detect.caffemodel models/sr.prototxt models/sr.caffemodel
var embeddedModels embed.FS

var modelFileNames = [4]string{
	"detect.prototxt",
	"detect.caffemodel",
	"sr.prototxt",
	"sr.caffemodel",
}

// EnsureModels ensures all 4 Caffe model files exist on disk inside targetDir
// (or a fallback temp directory when targetDir is empty). Existing non-empty
// files are reused without rewriting, matching QrCodeAutoConfiguration.java.
func EnsureModels(targetDir string) ([4]string, error) {
	var paths [4]string
	dir := strings.TrimSpace(targetDir)
	if dir == "" {
		dir = filepath.Join(defaultExeDir(), "models")
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return paths, fmt.Errorf("create model dir %s: %w", dir, err)
	}

	for i, name := range modelFileNames {
		dest := filepath.Join(dir, name)
		if info, err := os.Stat(dest); err == nil && info.Size() > 0 {
			paths[i] = dest
			continue
		}
		data, err := embeddedModels.ReadFile("models/" + name)
		if err != nil {
			return paths, fmt.Errorf("read embedded model %s: %w", name, err)
		}
		if err := os.WriteFile(dest, data, 0o644); err != nil {
			return paths, fmt.Errorf("write model %s: %w", dest, err)
		}
		paths[i] = dest
	}
	return paths, nil
}
