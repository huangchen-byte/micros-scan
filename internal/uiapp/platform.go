package uiapp

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/vivaui/viva/app"
)

// PlatformOps abstracts native OS dialogs and folder opening so headless tests
// can inject deterministic mocks.
type PlatformOps interface {
	PickDirectory(title, initial string) (string, error)
	PickImageFile(title string) (string, error)
	OpenFolder(path string) error
	CopyText(text string) error
}

// NativePlatformOps implements PlatformOps via Viva's native OS integrations.
type NativePlatformOps struct{}

func (NativePlatformOps) PickDirectory(title, initial string) (string, error) {
	dir := strings.TrimSpace(initial)
	if dir != "" {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			dir = ""
		}
	}
	return app.OpenDirectory(app.OpenDirectoryOptions{
		Title:            title,
		InitialDirectory: dir,
	})
}

func (NativePlatformOps) PickImageFile(title string) (string, error) {
	paths, err := app.OpenFiles(app.OpenFileOptions{
		Title: title,
		Filters: []app.FileFilter{
			{Name: "图片文件", Pattern: "*.png;*.jpg;*.jpeg;*.bmp;*.tif;*.tiff"},
		},
		AllowMultiple: false,
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", app.ErrCanceled
	}
	return paths[0], nil
}

func (NativePlatformOps) OpenFolder(path string) error {
	p := strings.TrimSpace(path)
	if p == "" {
		return fmt.Errorf("目录路径为空")
	}
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer", p).Start()
	case "linux":
		return exec.Command("xdg-open", p).Start()
	default:
		return app.OpenPath(p)
	}
}

func (NativePlatformOps) CopyText(text string) error {
	if text == "" {
		return fmt.Errorf("复制内容为空")
	}
	return app.SetClipboardText(text)
}
