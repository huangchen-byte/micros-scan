package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/draw"
	_ "image/png"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"micros-scan/assets"
	"micros-scan/internal/appctrl"
	"micros-scan/internal/uiapp"
)

func main() {
	configPath := flag.String("config", "", "指定 TOML 配置文件路径")
	headless := flag.Bool("headless", false, "以无头命令行模式运行（不启动桌面窗口）")
	autoStartLaunch := flag.Bool("autostart", false, "由操作系统开机自启拉起")
	flag.Parse()

	customConfigPath := strings.TrimSpace(*configPath)
	ctrl, err := appctrl.Open(customConfigPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "启动失败: %v\n", err)
		os.Exit(1)
	}

	if *headless {
		runHeadless(ctrl)
		return
	}
	runDesktop(ctrl, *autoStartLaunch)
}

func runHeadless(ctrl *appctrl.Controller) {
	defer ctrl.Shutdown()
	logger := ctrl.Logger()
	logger.Info("以 --headless 无头模式启动 Micros Scan")

	if err := ctrl.StartHeadless(context.Background()); err != nil {
		logger.Error("无头模式启动失败", slog.Any("error", err))
		os.Exit(1)
	}

	sigCtx, stopSig := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSig()
	<-sigCtx.Done()
	logger.Info("收到退出信号，正在优雅关闭...")
}

func runDesktop(ctrl *appctrl.Controller, autoStartLaunch bool) {
	defer ctrl.Shutdown()
	logger := ctrl.Logger()

	if skipped, err := ctrl.SyncAutoStartOnStartup(); err != nil {
		logger.Warn("同步开机自动启动配置失败", slog.Any("error", err))
	} else if skipped {
		logger.Debug("开发或临时目录进程跳过同步开机自动启动")
	}

	if err := ctrl.StartHTTPAutoIfEnabled(); err != nil {
		logger.Warn("自动启动本地 HTTP 调试服务失败", slog.Any("error", err))
	}

	inv := new(app.Invalidator)
	ctrl.SetOnChange(inv.Invalidate)

	model := uiapp.NewModel(uiapp.Deps{
		Controller:   ctrl,
		Manager:      ctrl.Manager(),
		Pipeline:     ctrl.Pipeline(),
		HTTP:         ctrl.HTTP(),
		LogBuffer:    ctrl.LogRing(),
		OnInvalidate: inv.Invalidate,
	})

	err := app.RunApplication(func(application *app.Application) error {
		var win *app.Window
		trayReady := false

		quitAll := func() {
			ctrl.Shutdown()
			application.Quit()
		}

		initBg := model.Theme().Background
		var openErr error
		win, openErr = desktop.OpenWindow(application, app.Config{
			Title:          "Micros Scan",
			Width:          1040,
			Height:         700,
			MinWidth:       760,
			MinHeight:      520,
			WindowMode:     app.WindowCustomTitlebar,
			TitlebarHeight: uiapp.TitlebarHeight,
			ClearColor: app.Color{
				Red:   float64(initBg.Red),
				Green: float64(initBg.Green),
				Blue:  float64(initBg.Blue),
				Alpha: float64(initBg.Alpha),
			},
			WindowBorderColor: model.WindowBorderColor,
			WindowControls:    model.WindowControlsStyle,
			Invalidator:       inv,
			OnCloseRequest: func(allow func()) {
				if ctrl.MinimizeToTray() && trayReady && win != nil {
					win.Hide()
					return
				}
				ctrl.Shutdown()
				allow()
			},
		}, ui.PageConfig{View: model.Page, Theme: model.Theme(), Styles: model.Styles()})
		if openErr != nil {
			return openErr
		}

		icon := loadTrayIcon()
		_, trayErr := application.AddStatusItem(app.StatusItemConfig{
			Tooltip: "Micros Scan",
			Icon:    icon,
			OnClick: func(app.StatusClick) {
				if win != nil {
					win.Show()
				}
			},
			Menu: func() []app.MenuItem {
				return []app.MenuItem{
					{
						Title: "显示主窗口",
						OnSelect: func() {
							if win != nil {
								win.Show()
							}
						},
					},
					{
						Title:    "隐藏窗口",
						Disabled: win == nil || win.Hidden(),
						OnSelect: func() {
							if win != nil {
								win.Hide()
							}
						},
					},
					{Separator: true},
					{
						Title:    "退出 Micros Scan",
						OnSelect: quitAll,
					},
				}
			},
		})
		if trayErr != nil {
			if !errors.Is(trayErr, app.ErrNoStatusArea) {
				logger.Warn("注册系统托盘图标失败", slog.Any("error", trayErr))
			}
		} else {
			trayReady = true
		}

		if autoStartLaunch && ctrl.StartMinimized() && trayReady && win != nil {
			win.Hide()
			logger.Info("开机自启已最小化至系统托盘")
		}

		return nil
	})
	if err != nil {
		logger.Error("桌面应用运行异常", slog.Any("error", err))
		os.Exit(1)
	}
}

func loadTrayIcon() app.StatusIcon {
	const size = 32
	rgba := image.NewNRGBA(image.Rect(0, 0, size, size))

	if img, _, err := image.Decode(bytes.NewReader(assets.IconPNG)); err == nil {
		b := img.Bounds()
		if b.Dx() > 0 && b.Dy() > 0 {
			// Nearest-neighbor scale to 32x32 straight RGBA.
			for y := 0; y < size; y++ {
				sy := b.Min.Y + y*b.Dy()/size
				for x := 0; x < size; x++ {
					sx := b.Min.X + x*b.Dx()/size
					rgba.Set(x, y, img.At(sx, sy))
				}
			}
			return app.StatusIcon{Size: size, RGBA: rgba.Pix}
		}
	}

	draw.Draw(rgba, rgba.Bounds(), image.Black, image.Point{}, draw.Src)
	return app.StatusIcon{Size: size, RGBA: rgba.Pix}
}
