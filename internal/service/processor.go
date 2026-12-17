package service

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	prefixUploadSuccess = "upload_success_"
	prefixUploadFailed  = "upload_failed_"
	prefixError         = "error_"

	// SubdirUploadError stores images whose remote upload failed.
	SubdirUploadError = "upload_error"
	// SubdirOCRError stores images that failed decoding or barcode/QR recognition.
	SubdirOCRError = "ocr_error"
)

// ArchiveDir returns the destination directory under backPath for the given task status.
// Returns empty string when backPath is blank.
func ArchiveDir(backPath string, status TaskStatus) string {
	base := strings.TrimSpace(backPath)
	if base == "" {
		return ""
	}
	switch status {
	case StatusFailed:
		return filepath.Join(base, SubdirUploadError)
	case StatusError:
		return filepath.Join(base, SubdirOCRError)
	default:
		return base
	}
}

// stripArchivePrefix removes any known status prefix from an archived file name
// so retries preserve the clean original filename.
func stripArchivePrefix(name string) string {
	for _, p := range []string{prefixUploadSuccess, prefixUploadFailed, prefixError} {
		if strings.HasPrefix(name, p) {
			return strings.TrimPrefix(name, p)
		}
	}
	return name
}

// uniqueTargetPath returns a non-colliding path inside dir for fileName.
func uniqueTargetPath(dir, fileName string, now time.Time) string {
	candidate := filepath.Join(dir, fileName)
	if _, err := os.Stat(candidate); os.IsNotExist(err) {
		return candidate
	}

	ext := filepath.Ext(fileName)
	stem := strings.TrimSuffix(fileName, ext)
	stamp := now.Format("20060102150405")
	for i := 1; i <= 1000; i++ {
		alt := filepath.Join(dir, fmt.Sprintf("%s_%s_%d%s", stem, stamp, i, ext))
		if _, err := os.Stat(alt); os.IsNotExist(err) {
			return alt
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s_%d%s", stem, now.UnixNano(), ext))
}

// archiveFile moves srcPath into backPath with prefix+originalName (handling cross-device
// moves and name collisions safely), or deletes srcPath if backPath is empty.
func archiveFile(srcPath, backPath, prefix, originalName string) (string, error) {
	if _, err := os.Stat(srcPath); os.IsNotExist(err) {
		return "", nil
	}

	if strings.TrimSpace(backPath) == "" {
		if err := os.Remove(srcPath); err != nil {
			return "", fmt.Errorf("remove processed file %s: %w", srcPath, err)
		}
		return "", nil
	}

	if err := os.MkdirAll(backPath, 0o755); err != nil {
		return "", fmt.Errorf("create backup dir %s: %w", backPath, err)
	}

	target := uniqueTargetPath(backPath, prefix+originalName, time.Now())
	if err := os.Rename(srcPath, target); err == nil {
		return target, nil
	}

	if err := copyFileSync(srcPath, target); err != nil {
		return "", fmt.Errorf("copy archive %s -> %s: %w", srcPath, target, err)
	}
	if err := os.Remove(srcPath); err != nil {
		return target, fmt.Errorf("remove source after archive copy %s: %w", srcPath, err)
	}
	return target, nil
}

func copyFileSync(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if out != nil {
			_ = out.Close()
		}
	}()

	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		out = nil
		_ = os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		out = nil
		_ = os.Remove(dst)
		return err
	}
	err = out.Close()
	out = nil
	return err
}
