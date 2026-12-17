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
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"micros-scan/assets"
	"micros-scan/internal/config"
	"micros-scan/internal/httpserver"
	"micros-scan/internal/logging"
	"micros-scan/internal/recognizer"
	"micros-scan/internal/recognizer/barcode"
	"micros-scan/internal/recognizer/wechat"
	"micros-scan/internal/service"
	"micros-scan/internal/uiapp"
	"micros-scan/internal/uploader"
)

type runtimeStack struct {
	cfg        *config.Config
	cfgPath    string
	logMgr     *logging.Manager
	qrRec      *wechat.Recognizer
	barRec     *barcode.Recognizer
	pipeline   *recognizer.Pipeline
	mgr        *service.Manager
	httpSrv    *httpserver.Server
	shutdownMu sync.Mutex
	stopped    bool
}

func initRuntime(configPath string) (*runtimeStack, error) {
	cfg, resolvedPath, err := config.Load(configPath)
	if err != nil {
		return nil, err
	}
	if err := cfg.EnsureRuntimeDirs(resolvedPath); err != nil {
		return nil, fmt.Errorf("初始化运行目录失败: %w", err)
	}

	logMgr, err := logging.NewManager(logging.Options{
		Dir:        cfg.Logging.Dir,
		Level:      cfg.Logging.Level,
		MaxSizeMB:  cfg.Logging.MaxSizeMB,
		MaxAgeDays: cfg.Logging.MaxAgeDays,
	})
	if err != nil {
		return nil, fmt.Errorf("初始化日志失败: %w", err)
	}
	logger := logMgr.Logger
	logger.Info("配置加载完成", slog.String("path", resolvedPath))

	nativeCache := filepath.Join(config.DefaultConfigDir(), "native")
	qrRec := wechat.NewRecognizer(wechat.Options{
		Enabled:       cfg.QRCode.Enabled,
		ModelDir:      cfg.QRCode.ModelDir,
		BridgeLibPath: cfg.QRCode.BridgeLibPath,
		NativeCache:   nativeCache,
		PoolSize:      cfg.Worker.Concurrency,
		Logger:        logger,
	})

	barRec := barcode.NewRecognizer(cfg.Barcode.Formats, cfg.Barcode.TryHarder, logger)
	pipeline := recognizer.NewPipeline(qrRec, barRec, cfg, logger)
	up := uploader.NewHTTPUploader(logger)
	mgr := service.NewManager(cfg, pipeline, up, logger)
	httpSrv := httpserver.NewServer(qrRec, logger)

	return &runtimeStack{
		cfg:      cfg,
		cfgPath:  resolvedPath,
		logMgr:   logMgr,
		qrRec:    qrRec,
		barRec:   barRec,
		pipeline: pipeline,
		mgr:      mgr,
		httpSrv:  httpSrv,
	}, nil
}

func (r *runtimeStack) shutdown() {
	r.shutdownMu.Lock()
	if r.stopped {
		r.shutdownMu.Unlock()
		return
	}
	r.stopped = true
	r.shutdownMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = r.httpSrv.Stop(ctx)
	r.mgr.Stop()
	_ = r.qrRec.Close()
	_ = r.logMgr.Close()
}

func main() {
	configPath := flag.String("config", "", "指定 TOML 配置文件路径")
	headless := flag.Bool("headless", false, "以无头命令行模式运行（不启动桌面窗口）")
	flag.Parse()

	rt, err := initRuntime(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "启动失败: %v\n", err)
		os.Exit(1)
	}

	if *headless {
		runHeadless(rt)
		return
	}
	runDesktop(rt)
}

func runHeadless(rt *runtimeStack) {
	defer rt.shutdown()
	logger := rt.logMgr.Logger
	logger.Info("以 --headless 无头模式启动 Micros Scan")

	if err := rt.mgr.Start(context.Background()); err != nil {
		logger.Error("启动目录监控失败", slog.Any("error", err))
		os.Exit(1)
	}
	if rt.cfg.HTTP.Enabled {
		if err := rt.httpSrv.Start(rt.cfg.HTTP); err != nil {
			logger.Error("启动本地 HTTP 调试服务失败", slog.Any("error", err))
			os.Exit(1)
		}
	}

	sigCtx, stopSig := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSig()
	<-sigCtx.Done()
	logger.Info("收到退出信号，正在优雅关闭...")
}

func runDesktop(rt *runtimeStack) {
	defer rt.shutdown()
	logger := rt.logMgr.Logger

	if rt.cfg.App.AutoStartMonitor {
		if err := rt.mgr.Start(context.Background()); err != nil {
			logger.Warn("自动启动目录监控未就绪（可在界面补充配置后启动）", slog.Any("error", err))
		}
	}
	if rt.cfg.HTTP.Enabled {
		if err := rt.httpSrv.Start(rt.cfg.HTTP); err != nil {
			logger.Warn("自动启动本地 HTTP 调试服务失败", slog.Any("error", err))
		}
	}

	inv := new(app.Invalidator)
	rt.mgr.SetOnChange(inv.Invalidate)
	rt.httpSrv.SetOnChange(inv.Invalidate)
	rt.logMgr.Ring.SetOnChange(inv.Invalidate)

	model := uiapp.NewModel(uiapp.Deps{
		Config:     rt.cfg,
		ConfigPath: rt.cfgPath,
		Manager:    rt.mgr,
		Pipeline:   rt.pipeline,
		HTTP:       rt.httpSrv,
		LogBuffer:  rt.logMgr.Ring,
		OnConfigChange: func(next *config.Config) {
			rt.shutdownMu.Lock()
			rt.cfg = next.Clone()
			rt.shutdownMu.Unlock()
		},
		OnInvalidate: inv.Invalidate,
	})

	err := app.RunApplication(func(application *app.Application) error {
		var win *app.Window
		trayReady := false

		quitAll := func() {
			rt.shutdown()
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
			Invalidator:    inv,
			OnCloseRequest: func(allow func()) {
				rt.shutdownMu.Lock()
				minTray := rt.cfg.App.MinimizeToTray
				rt.shutdownMu.Unlock()
				if minTray && trayReady && win != nil {
					win.Hide()
					return
				}
				rt.shutdown()
				allow()
			},
		}, ui.PageConfig{View: model.Page, Theme: model.Theme()})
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
				running := rt.mgr.Running()
				monitorTitle := "启动监控"
				if running {
					monitorTitle = "停止监控"
				}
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
						Title: monitorTitle,
						OnSelect: func() {
							if rt.mgr.Running() {
								model.StopMonitor()
							} else if !model.StartMonitor() {
								if win != nil {
									win.Show()
								}
							}
							inv.Invalidate()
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
