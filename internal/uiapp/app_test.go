package uiapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/oned"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"micros-scan/internal/appctrl"
	"micros-scan/internal/config"
	"micros-scan/internal/logging"
	"micros-scan/internal/recognizer"
	"micros-scan/internal/recognizer/barcode"
	"micros-scan/internal/service"
	"micros-scan/internal/uploader"
	"micros-scan/internal/version"
	"micros-scan/internal/watcher"
)

type fakeMonitor struct {
	mu         sync.Mutex
	running    bool
	version    uint64
	records    []service.TaskRecord
	stats      service.Stats
	updatedCfg *config.Config
	cfg        *config.Config
	startErr   error
}

func (f *fakeMonitor) Running() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}

func (f *fakeMonitor) Start(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return f.startErr
	}
	f.running = true
	return nil
}

func (f *fakeMonitor) Stop() {
	f.mu.Lock()
	f.running = false
	f.mu.Unlock()
}

func (f *fakeMonitor) UpdateConfig(cfg *config.Config) {
	f.mu.Lock()
	f.updatedCfg = cfg.Clone()
	f.mu.Unlock()
}

func (f *fakeMonitor) RecordsVersion() (uint64, service.Stats) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.version, f.stats
}

func (f *fakeMonitor) Snapshot() ([]service.TaskRecord, service.Stats) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]service.TaskRecord, len(f.records))
	copy(out, f.records)
	return out, f.stats
}

func (f *fakeMonitor) activeCfg() *config.Config {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updatedCfg != nil {
		return f.updatedCfg
	}
	return f.cfg
}

func (f *fakeMonitor) PendingFileCount() int64 {
	cfg := f.activeCfg()
	if cfg == nil {
		return 0
	}
	return watcher.CountMatchingFiles(cfg.Listen.ReadPath, cfg.Listen.AllowedExtensions)
}

func (f *fakeMonitor) EnsureArchiveDir(status service.TaskStatus) (string, error) {
	cfg := f.activeCfg()
	if cfg == nil {
		return "", nil
	}
	dir := service.ArchiveDir(cfg.Listen.BackPath, status)
	if dir == "" {
		return "", nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

type fakeHTTP struct {
	running bool
	addr    string
}

func (f *fakeHTTP) Running() bool { return f.running }
func (f *fakeHTTP) Addr() string {
	if !f.running {
		return ""
	}
	return f.addr
}
func (f *fakeHTTP) Start(cfg config.HTTPConfig) error {
	f.running = true
	f.addr = "http://127.0.0.1:51706/scan-config"
	return nil
}
func (f *fakeHTTP) Stop(context.Context) error {
	f.running = false
	return nil
}

type fakePlatform struct {
	pickedDir    string
	pickedDirs   []string
	pickDirCalls int
	onPickDir    func()
	pickedFile   string
	openedPaths  []string
	copiedTexts  []string
	copyErr      error
}

func (p *fakePlatform) PickDirectory(string, string) (string, error) {
	idx := p.pickDirCalls
	p.pickDirCalls++
	if p.onPickDir != nil {
		p.onPickDir()
	}
	if idx < len(p.pickedDirs) {
		return p.pickedDirs[idx], nil
	}
	return p.pickedDir, nil
}
func (p *fakePlatform) PickImageFile(string) (string, error) { return p.pickedFile, nil }
func (p *fakePlatform) OpenFolder(path string) error {
	p.openedPaths = append(p.openedPaths, path)
	return nil
}
func (p *fakePlatform) CopyText(text string) error {
	if p.copyErr != nil {
		return p.copyErr
	}
	p.copiedTexts = append(p.copiedTexts, text)
	return nil
}

func openHeadless(t *testing.T, m *Model) *app.Driver {
	t.Helper()
	page := ui.NewPage(ui.PageConfig{View: m.Page, Theme: m.Theme(), Styles: m.Styles()})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 1040, Height: 700}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return driver
}

func clickControl(t *testing.T, driver *app.Driver, prefix string) {
	t.Helper()
	clickControlNth(t, driver, prefix, 0)
}

func clickControlNth(t *testing.T, driver *app.Driver, prefix string, nth int) {
	t.Helper()
	seen := 0
	for _, hit := range driver.Snapshot().Hits {
		if strings.HasPrefix(hit.Label, prefix) {
			if seen == nth {
				b := hit.Bounds
				if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
					t.Fatal(err)
				}
				return
			}
			seen++
		}
	}
	t.Fatalf("no control #%d starting with %q on screen (found %d)", nth, prefix, seen)
}

func hasLabel(driver *app.Driver, want string) bool {
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, want) {
			return true
		}
	}
	return false
}

func hasText(driver *app.Driver, want string) bool {
	var all strings.Builder
	for _, txt := range driver.Snapshot().Texts {
		if strings.Contains(txt.Value, want) {
			return true
		}
		all.WriteString(txt.Value)
	}
	return strings.Contains(all.String(), want)
}

func hoverControl(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label {
			b := hit.Bounds
			if err := driver.Move(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no hit with label %q on screen", label)
}

func activeTooltipText(driver *app.Driver) string {
	var all strings.Builder
	for _, label := range driver.Snapshot().Labels {
		if label.Layer == ui.TooltipLayer {
			all.WriteString(label.Value)
		}
	}
	return all.String()
}

func createSampleBarcodePNG(t *testing.T, path, code string) {
	t.Helper()
	enc := oned.NewCode128Writer()
	bm, err := enc.Encode(code, gozxing.BarcodeFormat_CODE_128, 280, 70, nil)
	if err != nil {
		t.Fatal(err)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, 360, 120))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(canvas, image.Rect(40, 25, 40+bm.GetWidth(), 25+bm.GetHeight()), bm, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDashboardStartStopAndRetry(t *testing.T) {
	mon := &fakeMonitor{
		stats: service.Stats{Total: 1, Failed: 1},
		records: []service.TaskRecord{
			{
				ID:          "rec-1",
				TraceID:     "abcd1234",
				FileName:    "scan1.png",
				ArchivePath: "C:\\back\\upload_failed_scan1.png",
				Status:      service.StatusFailed,
				ErrorMsg:    "http 500",
				DurationMS:  22,
				Timestamp:   time.Now(),
			},
		},
	}
	cfg := config.Default()
	cfg.Listen.ReadPath = "C:\\watch"
	cfg.Listen.UploadURL = "http://127.0.0.1:9099/api"

	var startProbeCalls atomic.Int32
	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: cfg, Monitor: mon}),
		Manager:    mon,
		TestUploadURL: func(ctx context.Context, targetURL string, connectTimeout, readTimeout time.Duration) (uploader.ProbeResult, error) {
			startProbeCalls.Add(1)
			return uploader.ProbeResult{StatusCode: 200, Message: "连接成功：服务可用，接口存在（耗时 5ms）"}, nil
		},
	})
	driver := openHeadless(t, m)

	if !hasLabel(driver, "已停止") {
		t.Fatal("expected initial badge 已停止")
	}
	if hasText(driver, "WeChatQRCode") || hasText(driver, "ZXing") {
		t.Fatal("expected no engine library names visible in UI")
	}

	clickControl(t, driver, "开始监控")
	if !hasLabel(driver, "运行中") || !mon.Running() {
		t.Fatal("expected monitor running after clicking 开始监控")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if startProbeCalls.Load() > 0 && hasLabel(driver, "接口可用") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if startProbeCalls.Load() == 0 || !hasLabel(driver, "接口可用") {
		t.Fatal("expected starting monitor to refresh upload interface status automatically")
	}
	if hasLabel(driver, "关闭提示") {
		t.Fatal("expected no informational banner after starting monitor")
	}

	// Hovering a recent task record must display full record details in tooltip.
	hoverControl(t, driver, "处理记录:rec-1")
	if got := activeTooltipText(driver); !strings.Contains(got, "scan1.png") || !strings.Contains(got, "http 500") || !strings.Contains(got, "TID:abcd1234") {
		t.Fatalf("expected full record tooltip on hover, got %q", got)
	}
	if hasLabel(driver, "重试") {
		t.Fatal("expected retry button removed from recent task records")
	}

	clickControl(t, driver, "停止监控")
	stopDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(stopDeadline) {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if !mon.Running() && !m.monitorStopping.Load() && hasLabel(driver, "已停止") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !hasLabel(driver, "已停止") || mon.Running() {
		t.Fatal("expected monitor stopped after clicking 停止监控")
	}
	if hasLabel(driver, "关闭提示") {
		t.Fatal("expected no informational banner after stopping monitor")
	}
}

func TestDebugTabImageRecognizeAndHTTPServerToggle(t *testing.T) {
	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "barcode.png")
	createSampleBarcodePNG(t, imgPath, "UI-DBG-01")

	cfg := config.Default()
	cfg.QRCode.Enabled = false
	cfg.Barcode.Width = 0
	cfg.Barcode.Height = 0

	bar := barcode.NewRecognizer(cfg.Barcode.Formats, true, nil)
	pipeline := recognizer.NewPipeline(nil, bar, cfg, nil)
	httpCtrl := &fakeHTTP{}
	plat := &fakePlatform{pickedFile: imgPath}

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: cfg, Pipeline: pipeline}),
		Manager:    &fakeMonitor{},
		Pipeline:   pipeline,
		HTTP:       httpCtrl,
		Platform:   plat,
	})
	driver := openHeadless(t, m)

	clickControl(t, driver, "识别调试")
	if !hasLabel(driver, "单图识别调试") {
		t.Fatal("expected debug tab view")
	}

	clickControl(t, driver, "启动 HTTP 服务")
	if !httpCtrl.Running() || !hasLabel(driver, "HTTP :51706") {
		t.Fatal("expected local HTTP server started and conditional header pill shown")
	}
	if hasLabel(driver, "关闭提示") {
		t.Fatal("expected no informational banner after starting HTTP debug server")
	}

	clickControl(t, driver, "选择图片")
	clickControl(t, driver, "开始识别")
	if !hasLabel(driver, "UI-DBG-01_B") {
		t.Fatal("expected recognized barcode result UI-DBG-01_B in debug output")
	}
}

func TestSettingsTabSaveValidationAndPersistence(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config", "config.toml")
	cfg := config.Default()
	cfg.Barcode.X = 123

	mon := &fakeMonitor{}
	scanDir := filepath.Join(tmp, "scan-in")
	backDir := filepath.Join(tmp, "back-out")
	plat := &fakePlatform{pickedDirs: []string{scanDir, backDir}}
	var savedPath string
	var saveCount int

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{
			Config:     cfg,
			ConfigPath: cfgPath,
			Monitor:    mon,
			SaveConfig: func(p string, c *config.Config) error {
				savedPath = p
				saveCount++
				return config.Save(p, c)
			},
		}),
		Manager:  mon,
		Platform: plat,
	})
	driver := openHeadless(t, m)

	// Simulate Windows WM_ACTIVATE / repaint firing while native directory dialog is open.
	plat.onPickDir = func() {
		if err := driver.Resize(1041, 700); err != nil {
			t.Errorf("reentrant resize failed: %v", err)
		}
	}

	clickControl(t, driver, "配置管理")
	if !hasLabel(driver, "目录监听与远程上传") {
		t.Fatal("expected settings tab content")
	}
	if hasLabel(driver, "保存配置") || hasLabel(driver, "还原未保存修改") {
		t.Fatal("expected manual Save and Revert buttons removed")
	}
	if !hasLabel(driver, "恢复默认参数") {
		t.Fatal("expected 恢复默认参数 button visible")
	}
	for _, want := range []string{"监听目录", "备份目录", "远程上传地址"} {
		if !hasText(driver, want) {
			t.Fatalf("expected visible settings label %q", want)
		}
	}
	// Detailed descriptions for 监听目录 and 备份目录 must be hidden behind '?' icons until hovered.
	for _, hoverOnly := range []string{"扫描仪落盘图片的监控目录", "处理后按结果加前缀归档"} {
		if hasText(driver, hoverOnly) || strings.Contains(activeTooltipText(driver), hoverOnly) {
			t.Fatalf("expected %q hidden before hovering help icon", hoverOnly)
		}
	}
	hoverControl(t, driver, "监听目录说明")
	if got := activeTooltipText(driver); !strings.Contains(got, "扫描仪落盘图片的监控目录") {
		t.Fatalf("expected 监听目录 tooltip on hover, got %q", got)
	}
	hoverControl(t, driver, "备份目录说明")
	if got := activeTooltipText(driver); !strings.Contains(got, "处理后按结果加前缀归档") {
		t.Fatalf("expected 备份目录 tooltip on hover, got %q", got)
	}
	if err := driver.Move(5, 5); err != nil {
		t.Fatal(err)
	}
	if got := activeTooltipText(driver); got != "" {
		t.Fatalf("expected tooltip dismissed after pointer leaves help icon, got %q", got)
	}
	for _, hidden := range []string{"二维码识别引擎", "浏览模型目录", "原生桥接库路径", "一维条码兜底", "裁剪起点 X", "支持条码格式"} {
		if hasText(driver, hidden) {
			t.Fatalf("expected removed engine setting %q not to appear in settings view", hidden)
		}
	}

	// Picking listen directory and backup directory must run once each (no infinite loop) and auto-save immediately.
	// Directory rows display read-only path text + a "选择" button (nth 0 = 监听目录, nth 1 = 备份目录).
	clickControlNth(t, driver, "选择", 0)
	if plat.pickDirCalls != 1 {
		t.Fatalf("expected PickDirectory called once for listen dir, got %d", plat.pickDirCalls)
	}
	if savedPath != cfgPath || saveCount != 1 {
		t.Fatalf("expected immediate auto-save after picking listen dir (path=%q count=%d)", savedPath, saveCount)
	}
	if mon.updatedCfg == nil || mon.updatedCfg.Listen.ReadPath != scanDir {
		t.Fatalf("expected manager updated with picked readPath %q, got %+v", scanDir, mon.updatedCfg)
	}
	if !hasText(driver, scanDir) {
		t.Fatalf("expected full read-only listen dir path %q rendered on screen", scanDir)
	}
	if hasLabel(driver, "配置已自动保存") || hasLabel(driver, "关闭提示") {
		t.Fatal("expected no auto-save banner after editing settings")
	}

	clickControlNth(t, driver, "选择", 1)
	if plat.pickDirCalls != 2 {
		t.Fatalf("expected PickDirectory called once more for backup dir, got %d", plat.pickDirCalls)
	}
	if saveCount != 2 || mon.updatedCfg.Listen.BackPath != backDir {
		t.Fatalf("expected immediate auto-save with picked backPath %q, got %+v (count=%d)", backDir, mon.updatedCfg, saveCount)
	}

	// Clearing optional backup directory switches it to empty (direct delete mode) and auto-saves.
	clickControl(t, driver, "清空")
	if mon.updatedCfg.Listen.BackPath != "" {
		t.Fatalf("expected backup dir cleared to empty, got %q", mon.updatedCfg.Listen.BackPath)
	}

	// Advanced listen parameters are collapsed by default; expanding reveals the poll interval stepper.
	if hasText(driver, "轮询间隔 (ms)") {
		t.Fatal("expected advanced listen parameters collapsed by default")
	}
	clickControl(t, driver, "高级参数：轮询、超时与文件稳定检测")
	if err := driver.Advance(250 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "轮询间隔 (ms)") {
		t.Fatal("expected advanced listen parameters visible after expanding collapsible section")
	}
	// Step numeric control (轮询间隔 +500ms) using Viva inputnumber stepper.
	clickControl(t, driver, "增加轮询间隔")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if mon.updatedCfg.Listen.PollIntervalMS != 1500 {
		t.Fatalf("expected poll_interval_ms stepped from 1000 to 1500, got %d", mon.updatedCfg.Listen.PollIntervalMS)
	}

	// Verify default port (9099) and path (/api/micros-biz-file/eletricDoc/scanCode) are pre-filled;
	// typing only the remote upload IP immediately assembles and persists the full URL.
	if m.settings.uploadPort != "9099" || m.settings.uploadPath != config.DefaultUploadPath {
		t.Fatalf("expected default upload port=9099 and path=%q pre-filled, got port=%q path=%q", config.DefaultUploadPath, m.settings.uploadPort, m.settings.uploadPath)
	}
	clickControl(t, driver, "远程上传 IP")
	if err := driver.Type("192.168.1.10"); err != nil {
		t.Fatal(err)
	}

	wantURL := "http://192.168.1.10:9099/api/micros-biz-file/eletricDoc/scanCode"
	if mon.updatedCfg.Listen.EffectiveUploadURL() != wantURL {
		t.Fatalf("expected assembled upload URL %q, got %q", wantURL, mon.updatedCfg.Listen.EffectiveUploadURL())
	}
	reloaded, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("reload saved config failed: %v", err)
	}
	if reloaded.Listen.UploadHost != "192.168.1.10" || reloaded.Listen.UploadPort != config.DefaultUploadPort || reloaded.Listen.UploadPath != config.DefaultUploadPath || reloaded.Listen.UploadURL != wantURL {
		t.Fatalf("unexpected persisted 3-segment upload config: %+v", reloaded.Listen)
	}
	if reloaded.Barcode.X != 123 || reloaded.QRCode.Enabled != cfg.QRCode.Enabled {
		t.Fatalf("expected hidden QRCode/Barcode settings preserved across auto-save, got barcode.x=%d qrcode.enabled=%v", reloaded.Barcode.X, reloaded.QRCode.Enabled)
	}

	// Test invalid field rejection on instant edit (does not overwrite persisted valid config).
	prevCount := saveCount
	clickControl(t, driver, "远程上传端口")
	if err := driver.Type("99999"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasLabel(driver, "配置校验失败") {
		t.Fatal("expected validation error banner for invalid port")
	}
	if saveCount != prevCount {
		t.Fatalf("expected invalid edit not to call SaveConfig, count changed from %d to %d", prevCount, saveCount)
	}

	// Collapse advanced parameters so footer reset bar is in the 700px viewport, then verify two-step inline confirmation.
	clickControl(t, driver, "高级参数：轮询、超时与文件稳定检测")
	if err := driver.Advance(250 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	clickControl(t, driver, "恢复默认参数")
	if !m.settings.resetConfirmOpen || !hasLabel(driver, "确认恢复默认") {
		t.Fatal("expected inline confirmation before resetting defaults")
	}
	clickControl(t, driver, "确认恢复默认")
	def := config.Default()
	if mon.updatedCfg.Listen.ReadPath != def.Listen.ReadPath || mon.updatedCfg.Listen.BackPath != def.Listen.BackPath || mon.updatedCfg.Barcode.X != def.Barcode.X {
		t.Fatalf("expected defaults restored, got read=%q back=%q barcode.x=%d", mon.updatedCfg.Listen.ReadPath, mon.updatedCfg.Listen.BackPath, mon.updatedCfg.Barcode.X)
	}
	if mon.updatedCfg.Listen.UploadPort != config.DefaultUploadPort || mon.updatedCfg.Listen.UploadPath != config.DefaultUploadPath || mon.updatedCfg.Listen.UploadHost != "" {
		t.Fatalf("expected default upload port/path restored, got host=%q port=%d path=%q", mon.updatedCfg.Listen.UploadHost, mon.updatedCfg.Listen.UploadPort, mon.updatedCfg.Listen.UploadPath)
	}
	if !hasLabel(driver, "已恢复默认参数并保存至") {
		t.Fatal("expected reset-to-defaults auto-save confirmation banner")
	}

	// Switch to 并发与队列 via top segmented control and verify worker controls (model path section removed).
	clickControl(t, driver, "并发与队列")
	if !hasText(driver, "并发 Worker 数") {
		t.Fatal("expected worker controls in 并发与队列 category")
	}
	if hasText(driver, "识别引擎与运行目录") || hasText(driver, "model落盘路径") {
		t.Fatal("expected 识别引擎与运行目录 section removed from 并发与队列 category")
	}
	if hasText(driver, "配置文件:") {
		t.Fatal("expected config file path removed from top navigation bar")
	}

	// Switch to HTTP 调试 and verify conditional visibility of sub-settings.
	clickControl(t, driver, "HTTP 调试")
	if hasText(driver, "单图上限 (MB)") {
		t.Fatal("expected HTTP sub-settings hidden while HTTP debug service is disabled")
	}
	clickControl(t, driver, "启动时自动开启本地 HTTP 调试服务")
	if !mon.updatedCfg.HTTP.Enabled {
		t.Fatal("expected http.enabled toggled to true")
	}
	if !hasText(driver, "监听端口") || !hasText(driver, "单图上限 (MB)") {
		t.Fatal("expected HTTP sub-settings revealed after enabling HTTP debug service")
	}

	// Switch to 桌面与日志 via left sidebar, test segmented choice (日志级别) and switch (关闭窗口时最小化到系统托盘).
	clickControl(t, driver, "桌面与日志")
	if hasText(driver, "启动应用时自动开始监控") {
		t.Fatal("expected auto-start monitor toggle to be removed from settings UI")
	}
	clickControl(t, driver, "WARN")
	if mon.updatedCfg.Logging.Level != "warn" {
		t.Fatalf("expected logging.level updated to warn via segmented control, got %q", mon.updatedCfg.Logging.Level)
	}
	clickControl(t, driver, "关闭窗口时最小化到系统托盘")
	if mon.updatedCfg.App.MinimizeToTray != false {
		t.Fatalf("expected app.minimize_to_tray toggled to false via switch, got %v", mon.updatedCfg.App.MinimizeToTray)
	}
	if hasLabel(driver, "配置已自动保存") {
		t.Fatal("expected no auto-save banner after toggling settings switch")
	}

	// Test cross-category search in left sidebar and clearing search.
	clickControl(t, driver, "搜索配置项")
	if err := driver.Type("队列容量"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "搜索结果 (1 项)") || !hasText(driver, "队列容量") {
		t.Fatal("expected cross-category search to locate 队列容量")
	}
	clickControl(t, driver, "清除")
	if !hasText(driver, "桌面行为") {
		t.Fatal("expected clearing search to restore active category view")
	}
}

func TestSettingsAutoStartToggleVisibilityAndRollback(t *testing.T) {
	cfg := config.Default()
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	mon := &fakeMonitor{}

	var autoStartCalls []bool
	var autoStartErr error
	saveCalls := 0

	model := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{
			Config:     cfg,
			ConfigPath: cfgPath,
			Monitor:    mon,
			SetAutoStart: func(enabled bool) error {
				autoStartCalls = append(autoStartCalls, enabled)
				return autoStartErr
			},
			SaveConfig: func(path string, c *config.Config) error {
				saveCalls++
				return config.Save(path, c)
			},
		}),
		Manager:  mon,
		HTTP:     &fakeHTTP{},
		Platform: &fakePlatform{},
	})
	driver := openHeadless(t, model)

	clickControl(t, driver, "配置管理")
	clickControl(t, driver, "桌面与日志")

	if !hasText(driver, "开机自动启动") || !hasText(driver, "开机启动时最小化到托盘") {
		t.Fatal("expected both autostart switches visible by default")
	}

	// Disable autostart: setter called, sub-option hidden, persisted as false.
	clickControl(t, driver, "开机自动启动")
	if len(autoStartCalls) != 1 || autoStartCalls[0] != false {
		t.Fatalf("expected SetAutoStart(false) called once, got %v", autoStartCalls)
	}
	if mon.updatedCfg == nil || mon.updatedCfg.App.AutoStart {
		t.Fatalf("expected app.auto_start persisted as false, got %+v", mon.updatedCfg)
	}
	if hasText(driver, "开机启动时最小化到托盘") {
		t.Fatal("expected start-minimized sub-option hidden when autostart is disabled")
	}

	// Re-enable autostart: sub-option reappears and can be toggled independently.
	clickControl(t, driver, "开机自动启动")
	if len(autoStartCalls) != 2 || autoStartCalls[1] != true {
		t.Fatalf("expected SetAutoStart(true) called second, got %v", autoStartCalls)
	}
	if !hasText(driver, "开机启动时最小化到托盘") {
		t.Fatal("expected start-minimized sub-option visible after re-enabling autostart")
	}
	clickControl(t, driver, "开机启动时最小化到托盘")
	if mon.updatedCfg.App.StartMinimized != false {
		t.Fatalf("expected app.start_minimized toggled to false, got %v", mon.updatedCfg.App.StartMinimized)
	}
	if len(autoStartCalls) != 2 {
		t.Fatalf("toggling start_minimized should not call SetAutoStart again, got %v", autoStartCalls)
	}

	// Simulate OS autostart write failure: switch rolls back, config is not saved, banner shows error.
	saveCallsBefore := saveCalls
	autoStartErr = errors.New("registry access denied")
	clickControl(t, driver, "开机自动启动")
	if len(autoStartCalls) != 3 || autoStartCalls[2] != false {
		t.Fatalf("expected SetAutoStart(false) attempt, got %v", autoStartCalls)
	}
	if saveCalls != saveCallsBefore {
		t.Fatalf("expected SaveConfig not called on SetAutoStart failure, calls went from %d to %d", saveCallsBefore, saveCalls)
	}
	if !model.settings.autoStart || !model.deps.Controller.Config().App.AutoStart {
		t.Fatal("expected autoStart switch and config rolled back to true on failure")
	}
	if !hasText(driver, "开机启动时最小化到托盘") {
		t.Fatal("expected start-minimized sub-option to remain visible after rollback")
	}
	if !hasLabel(driver, "设置开机自动启动失败") {
		t.Fatal("expected error banner on SetAutoStart failure")
	}

	// Cross-category search locates 开机自动启动.
	autoStartErr = nil
	clickControl(t, driver, "搜索配置项")
	if err := driver.Type("开机自动启动"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "搜索结果 (1 项)") || !hasText(driver, "开机自动启动") {
		t.Fatal("expected cross-category search to locate 开机自动启动")
	}
}

func TestLogsTabFilterAndClear(t *testing.T) {
	ring := logging.NewRingBuffer(50)
	ring.Append(logging.Entry{
		Time:    time.Now(),
		Level:   slog.LevelInfo,
		TraceID: "11112222",
		Message: "扫描任务启动",
	})
	ring.Append(logging.Entry{
		Time:    time.Now(),
		Level:   slog.LevelError,
		TraceID: "99998888",
		Message: "上传超时异常",
		Attrs:   "url=http://192.168.21.223:9099/api/micros-biz-file/eletricDoc/scanCode error=context deadline exceeded",
	})

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: config.Default()}),
		Manager:    &fakeMonitor{},
		LogBuffer:  ring,
	})
	driver := openHeadless(t, m)

	clickControl(t, driver, "实时日志")
	if !hasLabel(driver, "扫描任务启动") || !hasLabel(driver, "上传超时异常") {
		t.Fatal("expected both log entries visible")
	}

	// Hovering a log entry must show full untruncated message + attrs in tooltip.
	hoverControl(t, driver, "日志详情:0")
	if got := activeTooltipText(driver); !strings.Contains(got, "上传超时异常") || !strings.Contains(got, "eletricDoc/scanCode") || !strings.Contains(got, "exceeded") {
		t.Fatalf("expected full log tooltip on hover, got %q", got)
	}

	// Filter to ERROR level via segmented choice control.
	clickControl(t, driver, "ERROR")
	if hasLabel(driver, "扫描任务启动") || !hasLabel(driver, "上传超时异常") {
		t.Fatal("expected only ERROR log visible after selecting ERROR segment")
	}

	clickControl(t, driver, "清空视图")
	if hasLabel(driver, "上传超时异常") || !hasLabel(driver, "实时日志 (0 条)") {
		t.Fatal("expected log view cleared")
	}
	if hasLabel(driver, "已清空当前日志视图") || hasLabel(driver, "关闭提示") {
		t.Fatal("expected no informational banner after clearing log view")
	}
}

func TestCustomTitlebarLayoutAndWindowControls(t *testing.T) {
	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: config.Default()}),
		Manager:    &fakeMonitor{},
	})
	page := ui.NewPage(ui.PageConfig{View: m.Page})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{
		Title:          "Micros Scan",
		Width:          1040,
		Height:         700,
		WindowMode:     app.WindowCustomTitlebar,
		TitlebarHeight: TitlebarHeight,
		WindowControls: m.WindowControlsStyle,
	}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)

	snap := driver.Snapshot()
	if !hasText(driver, "Micros Scan") {
		t.Fatal("expected app title rendered in custom titlebar")
	}
	wantTag := version.Display()
	if !hasText(driver, wantTag) {
		t.Fatalf("expected version tag %q rendered in custom titlebar", wantTag)
	}
	var titleBounds, tagBounds gfx.Rect
	var sawTitle, sawTag bool
	for _, lbl := range snap.Labels {
		if strings.Contains(lbl.Value, "Micros Scan") && lbl.Bounds.Y < TitlebarHeight {
			titleBounds = lbl.Bounds
			sawTitle = true
		}
		if strings.Contains(lbl.Value, wantTag) && lbl.Bounds.Y < TitlebarHeight {
			tagBounds = lbl.Bounds
			sawTag = true
		}
	}
	if !sawTitle || !sawTag {
		t.Fatalf("expected both title (%v) and version tag (%v) within titlebar", sawTitle, sawTag)
	}
	if tagBounds.X < titleBounds.X+titleBounds.Width {
		t.Fatalf("expected version tag (x=%.1f) to sit right of Micros Scan (right=%.1f)", tagBounds.X, titleBounds.X+titleBounds.Width)
	}
	if !hasLabel(driver, "已停止") {
		t.Fatal("expected header status badge rendered in custom titlebar")
	}

	foundControls := map[string]bool{}
	var minControlX float32 = 1040
	for _, hit := range snap.Hits {
		switch hit.Label {
		case "最小化", "最大化", "关闭":
			foundControls[hit.Label] = true
			if hit.Bounds.Y != 0 || hit.Bounds.Height != TitlebarHeight {
				t.Fatalf("expected window control %q aligned to top strip [0, %v], got %+v", hit.Label, TitlebarHeight, hit.Bounds)
			}
			if hit.Bounds.X < minControlX {
				minControlX = hit.Bounds.X
			}
		}
	}
	for _, want := range []string{"最小化", "最大化", "关闭"} {
		if !foundControls[want] {
			t.Fatalf("expected Viva custom titlebar control %q in hits", want)
		}
	}
	for _, label := range snap.Labels {
		if strings.Contains(label.Value, "已停止") {
			if label.Bounds.X+label.Bounds.Width > minControlX {
				t.Fatalf("expected header badge %q clear of window controls (badge right=%v, controls left=%v)", label.Value, label.Bounds.X+label.Bounds.Width, minControlX)
			}
		}
	}
	if hasLabel(driver, "HTTP 调试关闭") || hasLabel(driver, "识别引擎就绪") {
		t.Fatal("expected noisy default badges hidden from titlebar")
	}
}

func TestCustomTitlebarDisplaysInjectedAppVersion(t *testing.T) {
	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: config.Default()}),
		Manager:    &fakeMonitor{},
		AppVersion: "v2.3.4",
	})
	driver := openHeadless(t, m)

	snap := driver.Snapshot()
	var titleBounds, tagBounds gfx.Rect
	var sawTitle, sawTag bool
	for _, lbl := range snap.Labels {
		if strings.Contains(lbl.Value, "Micros Scan") && lbl.Bounds.Y < TitlebarHeight {
			titleBounds = lbl.Bounds
			sawTitle = true
		}
		if strings.Contains(lbl.Value, "v2.3.4") && lbl.Bounds.Y < TitlebarHeight {
			tagBounds = lbl.Bounds
			sawTag = true
		}
	}
	if !sawTitle || !sawTag {
		t.Fatalf("expected Micros Scan (%v) and injected tag v2.3.4 (%v) in titlebar", sawTitle, sawTag)
	}
	if tagBounds.X < titleBounds.X+titleBounds.Width {
		t.Fatalf("expected injected tag (x=%.1f) right of Micros Scan (right=%.1f)", tagBounds.X, titleBounds.X+titleBounds.Width)
	}
}

func TestStartMonitorWithMissingRequiredShowsWarningAndNavigatesToSettings(t *testing.T) {
	mon := &fakeMonitor{}
	cfg := config.Default()
	cfg.Listen.ReadPath = ""
	cfg.Listen.UploadHost = ""
	cfg.Listen.UploadURL = ""

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: cfg, Monitor: mon}),
		Manager:    mon,
	})
	// Switch settings category away from Listen to verify it jumps back to 监听与上传.
	m.settings.activeCategory = settingsCatDesktop
	m.settings.searchQuery = "日志"

	driver := openHeadless(t, m)

	if !hasText(driver, "启动监控前需补全") || !hasText(driver, "监听目录") || !hasText(driver, "远程上传地址") {
		t.Fatal("expected inline prerequisite banner on dashboard before starting")
	}

	clickControl(t, driver, "开始监控")
	if mon.Running() {
		t.Fatal("expected monitor not to start when required settings are empty")
	}
	if m.activeTab != TabSettings {
		t.Fatalf("expected activeTab switched to TabSettings, got %v", m.activeTab)
	}
	if m.settings.activeCategory != settingsCatListen || m.settings.searchQuery != "" {
		t.Fatalf("expected settings focused on listen category with cleared search, got cat=%v query=%q", m.settings.activeCategory, m.settings.searchQuery)
	}
	if !hasText(driver, "启动监控前请先补全必填项") {
		t.Fatal("expected non-blocking banner prompting missing required fields after redirecting to settings")
	}
	if !hasLabel(driver, "目录监听与远程上传") {
		t.Fatal("expected UI to land directly on settings listen view")
	}
}

func TestSettingsUploadURLTestButton(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config", "config.toml")
	cfg := config.Default()

	var mu sync.Mutex
	var testedURLs []string
	var nextErr error
	var nextMsg string
	doneCh := make(chan struct{}, 4)

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{
			Config:     cfg,
			ConfigPath: cfgPath,
			SaveConfig: config.Save,
		}),
		Manager: &fakeMonitor{},
		TestUploadURL: func(ctx context.Context, targetURL string, connectTimeout, readTimeout time.Duration) (uploader.ProbeResult, error) {
			mu.Lock()
			testedURLs = append(testedURLs, targetURL)
			err := nextErr
			msg := nextMsg
			mu.Unlock()
			defer func() { doneCh <- struct{}{} }()
			if err != nil {
				return uploader.ProbeResult{}, err
			}
			return uploader.ProbeResult{StatusCode: 200, Message: msg}, nil
		},
	})
	driver := openHeadless(t, m)

	clickControl(t, driver, "配置管理")

	// Empty IP should fail locally without invoking network tester.
	clickControl(t, driver, "测试连接")
	if !hasText(driver, "请先填写远程上传 IP / 主机") {
		t.Fatal("expected inline validation prompt when testing empty upload IP")
	}
	mu.Lock()
	if len(testedURLs) != 0 {
		t.Fatalf("expected tester not called for empty IP, got %v", testedURLs)
	}
	mu.Unlock()

	// Fill IP and test success.
	mu.Lock()
	nextErr = nil
	nextMsg = "连接成功：服务可用，接口存在（耗时 12ms）"
	mu.Unlock()

	clickControl(t, driver, "远程上传 IP")
	if err := driver.Type("192.168.1.20"); err != nil {
		t.Fatal(err)
	}
	if hasText(driver, "请先填写远程上传 IP / 主机") {
		t.Fatal("expected previous test message cleared after editing upload IP")
	}

	clickControl(t, driver, "测试连接")
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for upload URL test callback")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "连接成功：服务可用，接口存在（耗时 12ms）") {
		t.Fatal("expected success test message rendered inline")
	}
	wantURL := "http://192.168.1.20:9099/api/micros-biz-file/eletricDoc/scanCode"
	mu.Lock()
	if len(testedURLs) != 1 || testedURLs[0] != wantURL {
		t.Fatalf("expected tested URL %q, got %v", wantURL, testedURLs)
	}
	mu.Unlock()

	// Test failure case.
	mu.Lock()
	nextErr = errors.New("连接失败：服务可达，但接口不存在（HTTP 404，耗时 8ms）")
	mu.Unlock()

	clickControl(t, driver, "测试连接")
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for failure upload URL test callback")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "连接失败：服务可达，但接口不存在（HTTP 404，耗时 8ms）") {
		t.Fatal("expected failure test message rendered inline")
	}
}

func TestHeaderThemeSwitchTogglesAndPersists(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config", "config.toml")
	cfg := config.Default()

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{
			Config:     cfg,
			ConfigPath: cfgPath,
			SaveConfig: config.Save,
		}),
		Manager: &fakeMonitor{},
	})
	driver := openHeadless(t, m)

	if m.darkMode {
		t.Fatal("expected initial theme to be light")
	}

	clickControl(t, driver, "切换到暗色模式")
	if !m.darkMode {
		t.Fatal("expected theme switched to dark after clicking moon icon button")
	}
	darkBorder := m.WindowBorderColor()
	if darkBorder.Red > 0.2 || darkBorder.Green > 0.2 || darkBorder.Blue > 0.2 {
		t.Fatalf("expected dark window border color in dark mode, got %+v", darkBorder)
	}
	reloaded, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("reload config after dark toggle failed: %v", err)
	}
	if !reloaded.App.DarkMode {
		t.Fatal("expected dark_mode persisted as true in config.toml")
	}

	clickControl(t, driver, "切换到亮色模式")
	if m.darkMode {
		t.Fatal("expected theme switched back to light after clicking sun icon button")
	}
}

func TestDashboardRemainingDirCountAndStatTooltips(t *testing.T) {
	watchDir := t.TempDir()
	for _, name := range []string{"a.png", "b.JPG", "c.jpeg", "notes.txt", "partial.png.tmp"} {
		if err := os.WriteFile(filepath.Join(watchDir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(watchDir, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Listen.ReadPath = watchDir
	cfg.Listen.AllowedExtensions = []string{".png", ".jpg", ".jpeg"}
	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: cfg}),
		Manager:    &fakeMonitor{cfg: cfg},
	})
	driver := openHeadless(t, m)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if hasText(driver, "目录剩余") && hasText(driver, "3") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !hasText(driver, "目录剩余") || !hasText(driver, "3") {
		t.Fatal("expected 目录剩余 card to display count 3 for matching image files")
	}

	checks := []struct {
		hitLabel string
		wantTip  string
	}{
		{"总处理说明", "已处理完成的图片总数"},
		{"打开上传成功目录", "成功上传至远程接口"},
		{"打开上传失败目录", "远程接口上传失败"},
		{"打开识别异常目录", "未识别到二维码与条码"},
		{"队列待处理说明", "内存处理队列"},
		{"打开目录剩余目录", "当前监听目录中剩余"},
	}
	for _, tc := range checks {
		hoverControl(t, driver, tc.hitLabel)
		if got := activeTooltipText(driver); !strings.Contains(got, tc.wantTip) {
			t.Fatalf("expected tooltip for %q containing %q, got %q", tc.hitLabel, tc.wantTip, got)
		}
	}
}

func openHeadlessSized(t *testing.T, m *Model, width, height int) *app.Driver {
	t.Helper()
	page := ui.NewPage(ui.PageConfig{View: m.Page, Theme: m.Theme()})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: width, Height: height}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return driver
}

func clickExactControl(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label {
			b := hit.Bounds
			if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no control with exact label %q on screen", label)
}

func TestDashboardRecordFilterAndPagination(t *testing.T) {
	records := make([]service.TaskRecord, 0, 15)
	now := time.Now()
	for i := 1; i <= 11; i++ {
		records = append(records, service.TaskRecord{
			ID:        fmt.Sprintf("ok-%02d", i),
			TraceID:   fmt.Sprintf("ok%02d", i),
			FileName:  fmt.Sprintf("ok_%02d.png", i),
			Status:    service.StatusSuccess,
			Timestamp: now,
		})
	}
	for i := 1; i <= 2; i++ {
		records = append(records, service.TaskRecord{
			ID:        fmt.Sprintf("fail-%02d", i),
			TraceID:   fmt.Sprintf("fl%02d", i),
			FileName:  fmt.Sprintf("fail_%02d.png", i),
			Status:    service.StatusFailed,
			ErrorMsg:  "http 500",
			Timestamp: now,
		})
	}
	for i := 1; i <= 2; i++ {
		records = append(records, service.TaskRecord{
			ID:        fmt.Sprintf("err-%02d", i),
			TraceID:   fmt.Sprintf("er%02d", i),
			FileName:  fmt.Sprintf("err_%02d.png", i),
			Status:    service.StatusError,
			ErrorMsg:  "decode failed",
			Timestamp: now,
		})
	}

	mon := &fakeMonitor{records: records}
	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: config.Default(), Monitor: mon}),
		Manager:    mon,
	})
	driver := openHeadlessSized(t, m, 1040, 1600)

	// Page 1 shows first 10 records (ok_01..ok_10), not ok_11.
	if !hasText(driver, "ok_01.png") || !hasText(driver, "ok_10.png") || hasText(driver, "ok_11.png") {
		t.Fatal("expected page 1 of records to display first 10 items only")
	}

	// Switch to page 2 by clicking page number "2".
	clickControl(t, driver, "2")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if hasText(driver, "ok_01.png") || !hasText(driver, "ok_11.png") || !hasText(driver, "err_02.png") {
		t.Fatal("expected page 2 of records to display items 11..15")
	}

	// Filter to 上传失败: resets to page 1 and displays only failed records.
	clickExactControl(t, driver, "上传失败")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.recordsPager.Page != 1 {
		t.Fatalf("expected filter change to reset page to 1, got %d", m.recordsPager.Page)
	}
	if !hasText(driver, "fail_01.png") || !hasText(driver, "fail_02.png") || hasText(driver, "ok_01.png") || hasText(driver, "err_01.png") {
		t.Fatal("expected 上传失败 filter to display only failed records")
	}

	// Filter to 识别异常.
	clickExactControl(t, driver, "识别异常")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "err_01.png") || !hasText(driver, "err_02.png") || hasText(driver, "fail_01.png") {
		t.Fatal("expected 识别异常 filter to display only errored records")
	}

	// Filter to 上传成功 (11 items -> 2 pages).
	clickExactControl(t, driver, "上传成功")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "ok_01.png") || hasText(driver, "ok_11.png") || hasText(driver, "err_01.png") {
		t.Fatal("expected 上传成功 filter page 1 to display ok_01..ok_10")
	}
	if !hasText(driver, "10 条/页") {
		t.Fatal("expected page size selector displaying 10 条/页")
	}
}

func TestLogsTabPagination(t *testing.T) {
	ring := logging.NewRingBuffer(50)
	now := time.Now()
	for i := 1; i <= 14; i++ {
		ring.Append(logging.Entry{
			Time:    now,
			Level:   slog.LevelInfo,
			TraceID: fmt.Sprintf("tid%02d", i),
			Message: fmt.Sprintf("日志条目_%02d", i),
		})
	}

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: config.Default()}),
		Manager:    &fakeMonitor{},
		LogBuffer:  ring,
	})
	driver := openHeadlessSized(t, m, 1040, 1600)

	clickControl(t, driver, "实时日志")
	// Snapshot returns newest first: 日志条目_14..日志条目_05 on page 1.
	if !hasText(driver, "日志条目_14") || !hasText(driver, "日志条目_05") || hasText(driver, "日志条目_04") {
		t.Fatal("expected logs page 1 to display newest 10 entries (14..05)")
	}

	clickControl(t, driver, "2")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if hasText(driver, "日志条目_14") || !hasText(driver, "日志条目_04") || !hasText(driver, "日志条目_01") {
		t.Fatal("expected logs page 2 to display remaining 4 entries (04..01)")
	}
}

func TestSettingsAllowedExtensionsConfirmModal(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config", "config.toml")
	cfg := config.Default()
	mon := &fakeMonitor{}

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{
			Config:     cfg,
			ConfigPath: cfgPath,
			Monitor:    mon,
			SaveConfig: config.Save,
		}),
		Manager: mon,
	})
	driver := openHeadlessSized(t, m, 1040, 1200)

	clickControl(t, driver, "配置管理")
	clickControl(t, driver, "高级参数：轮询、超时与文件稳定检测")
	if err := driver.Advance(250 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	clickExactControl(t, driver, "修改")
	if err := driver.Advance(250 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !m.settings.extEditOpen || !hasText(driver, "请找系统管理员确认是否已新增支持对应格式，避免上传失败") {
		t.Fatal("expected inline allowed extensions editor with warning text")
	}

	// Edit draft and click 暂不修改 -> must NOT persist.
	clickControl(t, driver, "允许扩展名输入框")
	if err := driver.Type(", .png"); err != nil {
		t.Fatal(err)
	}
	clickExactControl(t, driver, "暂不修改")
	if err := driver.Advance(250 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if m.settings.extEditOpen {
		t.Fatal("expected inline editor closed after clicking 暂不修改")
	}
	if m.settings.allowedExtensions != ".jpg" || mon.updatedCfg != nil {
		t.Fatalf("expected cancel not to save changes, got ext=%q updatedCfg=%v", m.settings.allowedExtensions, mon.updatedCfg)
	}

	// Open again, edit, and click 确认修改 -> must persist.
	clickExactControl(t, driver, "修改")
	if err := driver.Advance(250 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	clickControl(t, driver, "允许扩展名输入框")
	if err := driver.Type(", .png"); err != nil {
		t.Fatal(err)
	}
	clickExactControl(t, driver, "确认修改")
	if err := driver.Advance(250 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if m.settings.extEditOpen {
		t.Fatal("expected inline editor closed after clicking 确认修改")
	}
	if mon.updatedCfg == nil || len(mon.updatedCfg.Listen.AllowedExtensions) != 2 || mon.updatedCfg.Listen.AllowedExtensions[1] != ".png" {
		t.Fatalf("expected confirmed extensions persisted, got %+v", mon.updatedCfg)
	}
}

func TestDashboardUploadStatusButtonsAndJumpToSettings(t *testing.T) {
	cfg := config.Default()
	cfg.Listen.UploadHost = "192.168.1.30"
	_ = cfg.Listen.SyncUploadFields()

	doneCh := make(chan struct{}, 2)
	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: cfg}),
		Manager:    &fakeMonitor{},
		TestUploadURL: func(ctx context.Context, targetURL string, connectTimeout, readTimeout time.Duration) (uploader.ProbeResult, error) {
			defer func() { doneCh <- struct{}{} }()
			return uploader.ProbeResult{StatusCode: 200, Message: "连接成功：服务可用，接口存在（耗时 9ms）"}, nil
		},
	})
	driver := openHeadless(t, m)

	if !hasText(driver, "上传接口状态") || !hasText(driver, "192.168.1.30") {
		t.Fatal("expected 上传接口状态 row with effective URL displayed on dashboard")
	}

	clickExactControl(t, driver, "测试连接")
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for dashboard upload status test")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasLabel(driver, "接口可用") || !hasText(driver, "连接成功：服务可用，接口存在（耗时 9ms）") {
		t.Fatal("expected dashboard upload status updated to 接口可用")
	}

	clickExactControl(t, driver, "配置接口")
	if m.activeTab != TabSettings || m.settings.activeCategory != settingsCatListen {
		t.Fatalf("expected 配置接口 button to jump to settings listen category, got tab=%v cat=%v", m.activeTab, m.settings.activeCategory)
	}
}

func TestDashboardStatCardsClickOpensFolders(t *testing.T) {
	tmp := t.TempDir()
	watchDir := filepath.Join(tmp, "watch")
	backDir := filepath.Join(tmp, "backImg")
	if err := os.MkdirAll(watchDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Listen.ReadPath = watchDir
	cfg.Listen.BackPath = backDir

	plat := &fakePlatform{}
	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: cfg}),
		Manager:    &fakeMonitor{cfg: cfg, stats: service.Stats{Total: 6, Success: 3, Failed: 2, Error: 1}},
		Platform:   plat,
	})
	driver := openHeadless(t, m)

	if hasLabel(driver, "打开总处理目录") || hasLabel(driver, "打开队列待处理目录") {
		t.Fatal("expected 总处理 and 队列待处理 not to be clickable folder controls")
	}

	clickExactControl(t, driver, "打开上传成功目录")
	clickExactControl(t, driver, "打开上传失败目录")
	clickExactControl(t, driver, "打开识别异常目录")
	clickExactControl(t, driver, "打开目录剩余目录")

	want := []string{
		backDir,
		filepath.Join(backDir, service.SubdirUploadError),
		filepath.Join(backDir, service.SubdirOCRError),
		watchDir,
	}
	if len(plat.openedPaths) != len(want) {
		t.Fatalf("expected %d opened paths, got %d (%v)", len(want), len(plat.openedPaths), plat.openedPaths)
	}
	for i, w := range want {
		if plat.openedPaths[i] != w {
			t.Fatalf("openedPaths[%d] = %q, want %q", i, plat.openedPaths[i], w)
		}
	}
	for _, sub := range []string{backDir, filepath.Join(backDir, service.SubdirUploadError), filepath.Join(backDir, service.SubdirOCRError)} {
		if info, err := os.Stat(sub); err != nil || !info.IsDir() {
			t.Fatalf("expected directory %q to exist after clicking stat card: %v", sub, err)
		}
	}
}

func findHitBounds(driver *app.Driver, label string) (gfx.Rect, bool) {
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label {
			return hit.Bounds, true
		}
	}
	return gfx.Rect{}, false
}

func findToastLabelBounds(driver *app.Driver, text string) (gfx.Rect, bool) {
	for _, lbl := range driver.Snapshot().Labels {
		if lbl.Layer == ui.ToastLayer && strings.Contains(lbl.Value, text) {
			return lbl.Bounds, true
		}
	}
	return gfx.Rect{}, false
}

func TestDashboardCopyDirectoryPathsAndToast(t *testing.T) {
	watchDir := filepath.Join(t.TempDir(), "scanImg")
	backDir := filepath.Join(t.TempDir(), "backImg")

	cfg := config.Default()
	cfg.Listen.ReadPath = watchDir
	cfg.Listen.BackPath = backDir

	plat := &fakePlatform{}
	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: cfg}),
		Manager:    &fakeMonitor{},
		Platform:   plat,
	})
	driver := openHeadless(t, m)

	copyReadBounds, ok := findHitBounds(driver, "复制监听目录")
	if !ok {
		t.Fatal("expected 复制监听目录 icon button on dashboard")
	}
	openReadBounds, ok := findHitBounds(driver, "打开监听目录")
	if !ok {
		t.Fatal("expected 打开监听目录 button on dashboard")
	}
	if copyReadBounds.X >= openReadBounds.X {
		t.Fatalf("expected 复制监听目录 (x=%.1f) to sit left of 打开监听目录 (x=%.1f)", copyReadBounds.X, openReadBounds.X)
	}

	copyBackBounds, ok := findHitBounds(driver, "复制备份目录")
	if !ok {
		t.Fatal("expected 复制备份目录 icon button on dashboard")
	}
	openBackBounds, ok := findHitBounds(driver, "打开备份目录")
	if !ok {
		t.Fatal("expected 打开备份目录 button on dashboard")
	}
	if copyBackBounds.X >= openBackBounds.X {
		t.Fatalf("expected 复制备份目录 (x=%.1f) to sit left of 打开备份目录 (x=%.1f)", copyBackBounds.X, openBackBounds.X)
	}

	clickExactControl(t, driver, "复制监听目录")
	if len(plat.copiedTexts) != 1 || plat.copiedTexts[0] != watchDir {
		t.Fatalf("expected copiedTexts=[%q], got %v", watchDir, plat.copiedTexts)
	}
	toastBounds, ok := findToastLabelBounds(driver, "复制成功")
	if !ok {
		t.Fatal("expected 复制成功 toast on ToastLayer after clicking 复制监听目录")
	}
	if toastBounds.Y < TitlebarHeight {
		t.Fatalf("expected top-right toast below titlebar (Y >= %.1f), got Y=%.1f", TitlebarHeight, toastBounds.Y)
	}
	if toastBounds.X <= 520 {
		t.Fatalf("expected top-right toast on right side (X > 520), got X=%.1f", toastBounds.X)
	}

	if err := driver.Advance(2500 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := driver.Advance(500 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if m.toaster.Len() != 0 {
		t.Fatalf("expected toast to expire after timeout, still have %d", m.toaster.Len())
	}
	if _, stillUp := findToastLabelBounds(driver, "复制成功"); stillUp {
		t.Fatal("expected 复制成功 toast label removed after expiry")
	}

	clickExactControl(t, driver, "复制备份目录")
	if len(plat.copiedTexts) != 2 || plat.copiedTexts[1] != backDir {
		t.Fatalf("expected copiedTexts[1]=%q, got %v", backDir, plat.copiedTexts)
	}
	if _, ok := findToastLabelBounds(driver, "复制成功"); !ok {
		t.Fatal("expected 复制成功 toast after clicking 复制备份目录")
	}

	// Empty backup path should omit 复制备份目录 while keeping 复制监听目录.
	cfgEmpty := config.Default()
	cfgEmpty.Listen.ReadPath = watchDir
	cfgEmpty.Listen.BackPath = ""
	mEmpty := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: cfgEmpty}),
		Manager:    &fakeMonitor{},
		Platform:   &fakePlatform{},
	})
	driverEmpty := openHeadless(t, mEmpty)
	if _, ok := findHitBounds(driverEmpty, "复制监听目录"); !ok {
		t.Fatal("expected 复制监听目录 when ReadPath is non-empty")
	}
	if _, ok := findHitBounds(driverEmpty, "复制备份目录"); ok {
		t.Fatal("expected 复制备份目录 to be hidden when BackPath is empty")
	}
}

func TestDarkModeSwitchThumbContrastsWithTrack(t *testing.T) {
	dark := gfx.DarkTheme()
	for _, tc := range []struct {
		name     string
		state    gfx.State
		progress float32
	}{
		{name: "off", state: gfx.State{}, progress: 0},
		{name: "on", state: gfx.State{}, progress: 1},
		{name: "disabled-off", state: gfx.State{Disabled: true}, progress: 0},
		{name: "disabled-on", state: gfx.State{Disabled: true}, progress: 1},
	} {
		look := microsSwitchRecipe(dark, tc.state, tc.progress)
		if look.Thumb == look.Track {
			t.Fatalf("%s: expected thumb color (%+v) to contrast with track color (%+v)", tc.name, look.Thumb, look.Track)
		}
	}
	onLook := microsSwitchRecipe(dark, gfx.State{}, 1)
	if onLook.Track != dark.Primary || onLook.Thumb != dark.PrimaryForeground {
		t.Fatalf("expected enabled-on dark switch track=%+v thumb=%+v, got track=%+v thumb=%+v",
			dark.Primary, dark.PrimaryForeground, onLook.Track, onLook.Thumb)
	}

	cfg := config.Default()
	cfg.App.DarkMode = true
	cfg.Listen.ScanExistingOnStart = true
	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: cfg}),
		Manager:    &fakeMonitor{},
	})
	driver := openHeadless(t, m)

	clickControl(t, driver, "配置管理")
	clickControl(t, driver, "搜索配置项")
	if err := driver.Type("扫描存量"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	swBounds, ok := findHitBounds(driver, "启动监控时扫描存量图片")
	if !ok {
		t.Fatal("expected 启动监控时扫描存量图片 switch on settings page")
	}
	var sawTrack, sawThumb bool
	for _, prim := range driver.Snapshot().Primitives {
		r := prim.Bounds
		if r.X+r.Width < swBounds.X || r.X > swBounds.X+swBounds.Width ||
			r.Y+r.Height < swBounds.Y || r.Y > swBounds.Y+swBounds.Height {
			continue
		}
		if prim.Color == dark.Primary {
			sawTrack = true
		}
		if prim.Color == dark.PrimaryForeground {
			sawThumb = true
		}
	}
	if !sawTrack || !sawThumb {
		t.Fatalf("expected dark-mode ON switch to paint both Primary track (%v) and PrimaryForeground thumb (%v)", sawTrack, sawThumb)
	}
}

func TestDebugResultTextSelectionAndCustomButtonFocusRing(t *testing.T) {
	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "barcode_select.png")
	createSampleBarcodePNG(t, imgPath, "UI-DBG-SEL-01")

	cfg := config.Default()
	cfg.QRCode.Enabled = false
	cfg.Barcode.Width = 0
	cfg.Barcode.Height = 0
	bar := barcode.NewRecognizer(cfg.Barcode.Formats, true, nil)
	pipeline := recognizer.NewPipeline(nil, bar, cfg, nil)

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: cfg, Pipeline: pipeline}),
		Manager:    &fakeMonitor{},
		Pipeline:   pipeline,
		Platform:   &fakePlatform{pickedFile: imgPath},
	})
	driver := openHeadless(t, m)

	// Tab into the custom header theme toggle button and verify its focus ring is painted.
	var themeHit gfx.Hit
	var foundThemeHit bool
	for _, h := range driver.Snapshot().Hits {
		if h.Label == "切换到暗色模式" {
			themeHit = h
			foundThemeHit = true
			break
		}
	}
	if !foundThemeHit {
		t.Fatal("expected 切换到暗色模式 button in snapshot hits")
	}
	ringColor := m.Theme().Ring
	countRingNear := func(snap app.Snapshot, target gfx.Rect) int {
		pad := float32(6)
		n := 0
		for _, prim := range snap.Primitives {
			if prim.Color != ringColor {
				continue
			}
			r := prim.Bounds
			if r.Width == 0 && r.Height == 0 {
				pt := prim.Points[0]
				if pt.X < target.X-pad || pt.X > target.X+target.Width+pad ||
					pt.Y < target.Y-pad || pt.Y > target.Y+target.Height+pad {
					continue
				}
				n++
				continue
			}
			if r.X+r.Width < target.X-pad || r.X > target.X+target.Width+pad ||
				r.Y+r.Height < target.Y-pad || r.Y > target.Y+target.Height+pad {
				continue
			}
			n++
		}
		return n
	}
	primsBefore := countRingNear(driver.Snapshot(), themeHit.Bounds)

	focusedThemeBtn := false
	for i := 0; i < 16; i++ {
		if err := driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
		if driver.Snapshot().Focused == themeHit.ID {
			focusedThemeBtn = true
			break
		}
	}
	if !focusedThemeBtn {
		t.Fatal("expected Tab navigation to focus custom header button 切换到暗色模式")
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	primsAfter := countRingNear(driver.Snapshot(), themeHit.Bounds)
	if primsAfter <= primsBefore {
		t.Fatalf("expected focus ring primitives painted around focused custom header button (before=%d, after=%d)", primsBefore, primsAfter)
	}

	// Switch to debug tab, run recognition, and verify read-only output is selectable.
	clickControl(t, driver, "识别调试")
	clickControl(t, driver, "选择图片")
	clickControl(t, driver, "开始识别")
	if !hasLabel(driver, "UI-DBG-SEL-01_B") {
		t.Fatal("expected recognized barcode result UI-DBG-SEL-01_B in debug output")
	}
	m.debug.resultSelection.SelectAll()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.debug.resultSelection.Has() {
		t.Fatal("expected TextSelectionArea to hold a selection after SelectAll")
	}
	if got := m.debug.resultSelection.Text(); !strings.Contains(got, "UI-DBG-SEL-01_B") {
		t.Fatalf("expected selected debug output text to contain UI-DBG-SEL-01_B, got %q", got)
	}
}

type versionedFakeMonitor struct {
	*fakeMonitor
	version       uint64
	snapshotCalls int
}

func (v *versionedFakeMonitor) RecordsVersion() (uint64, service.Stats) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.version, v.stats
}

func (v *versionedFakeMonitor) Snapshot() ([]service.TaskRecord, service.Stats) {
	v.mu.Lock()
	v.snapshotCalls++
	v.mu.Unlock()
	return v.fakeMonitor.Snapshot()
}

func TestVersionedDashboardAndLogsCacheSkipsRedundantSnapshots(t *testing.T) {
	vm := &versionedFakeMonitor{
		fakeMonitor: &fakeMonitor{
			records: []service.TaskRecord{
				{
					ID:             "rec-1",
					TraceID:        "tid-1",
					FileName:       "page1.jpg",
					RecognizedCode: "QR-001",
					Engine:         "qrcode",
					Status:         service.StatusSuccess,
					DurationMS:     12,
					Timestamp:      time.Now(),
				},
			},
			stats: service.Stats{Total: 1, Success: 1},
		},
		version: 1,
	}
	ring := logging.NewRingBuffer(50)
	ring.Append(logging.Entry{
		Time:    time.Now(),
		Level:   slog.LevelInfo,
		TraceID: "tid-1",
		Message: "初始日志记录",
	})

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: config.Default(), Monitor: vm}),
		Manager:    vm,
		LogBuffer:  ring,
	})
	driver := openHeadless(t, m)

	if vm.snapshotCalls != 1 {
		t.Fatalf("expected 1 initial Snapshot call, got %d", vm.snapshotCalls)
	}
	if !hasText(driver, "page1.jpg") {
		t.Fatal("expected initial record page1.jpg rendered on dashboard")
	}

	// Repainting without record mutations must reuse the cached slice without calling Snapshot again.
	for i := 0; i < 3; i++ {
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	if vm.snapshotCalls != 1 {
		t.Fatalf("expected cached dashboard repaint to skip Snapshot (want 1, got %d)", vm.snapshotCalls)
	}

	// Advancing version must invalidate cache and render the new record.
	vm.mu.Lock()
	vm.records = append([]service.TaskRecord{
		{
			ID:             "rec-2",
			TraceID:        "tid-2",
			FileName:       "page2.jpg",
			RecognizedCode: "QR-002",
			Engine:         "qrcode",
			Status:         service.StatusSuccess,
			DurationMS:     9,
			Timestamp:      time.Now(),
		},
	}, vm.records...)
	vm.stats.Total = 2
	vm.stats.Success = 2
	vm.version++
	vm.mu.Unlock()

	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if vm.snapshotCalls != 2 {
		t.Fatalf("expected Snapshot called once after version bump (want 2, got %d)", vm.snapshotCalls)
	}
	if !hasText(driver, "page2.jpg") {
		t.Fatal("expected new record page2.jpg rendered after version bump")
	}

	// Verify live logs view tracks RingBuffer.Version() across Append and Clear.
	clickControl(t, driver, "实时日志")
	if !hasText(driver, "初始日志记录") {
		t.Fatal("expected initial log entry rendered")
	}
	v1 := m.logs.cache.version
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.logs.cache.version != v1 {
		t.Fatalf("expected cached log version %d unchanged across idle repaint, got %d", v1, m.logs.cache.version)
	}
	ring.Append(logging.Entry{
		Time:    time.Now(),
		Level:   slog.LevelInfo,
		TraceID: "tid-2",
		Message: "新增日志记录",
	})
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "新增日志记录") || m.logs.cache.version <= v1 {
		t.Fatal("expected appended log entry rendered and cachedVersion advanced")
	}
}

func TestSettingsRegistryCountAndSearchInSync(t *testing.T) {
	if len(settingsRegistry) != 27 {
		t.Fatalf("expected 27 registered settings items, got %d", len(settingsRegistry))
	}
	for i, item := range settingsRegistry {
		if strings.TrimSpace(item.keywords) == "" {
			t.Fatalf("settingsRegistry[%d] has empty keywords", i)
		}
		if item.render == nil {
			t.Fatalf("settingsRegistry[%d] has nil render func", i)
		}
	}

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: config.Default()}),
		Manager:    &fakeMonitor{},
	})
	changed := false

	advItems := settingsItemsFor(m, settingsCatListen, settingsGroupListenAdvanced, &changed)
	wantBadge := fmt.Sprintf("%d 项", len(advItems))

	driver := openHeadless(t, m)
	clickControl(t, driver, "配置管理")
	if !hasText(driver, wantBadge) {
		t.Fatalf("expected collapsible badge %q matching settingsItemsFor count %d", wantBadge, len(advItems))
	}

	// Toggling autoStart dynamically updates both settingsItemsFor and searchSettingsItems.
	m.settings.autoStart = true
	if got := len(settingsItemsFor(m, settingsCatDesktop, settingsGroupDesktopBehavior, &changed)); got != 3 {
		t.Fatalf("expected 3 desktop behavior items with autoStart=true, got %d", got)
	}
	if got := len(searchSettingsItems(m, "静默启动", &changed)); got != 1 {
		t.Fatalf("expected start-minimized item searchable with autoStart=true, got %d", got)
	}

	m.settings.autoStart = false
	if got := len(settingsItemsFor(m, settingsCatDesktop, settingsGroupDesktopBehavior, &changed)); got != 2 {
		t.Fatalf("expected 2 desktop behavior items with autoStart=false, got %d", got)
	}
	if got := len(searchSettingsItems(m, "静默启动", &changed)); got != 0 {
		t.Fatalf("expected start-minimized item hidden from search with autoStart=false, got %d", got)
	}
}

func TestNarrowWindow760AllTabsRenderCleanly(t *testing.T) {
	cfg := config.Default()
	cfg.Listen.ReadPath = t.TempDir()
	cfg.Listen.UploadHost = "192.168.1.21"
	_ = cfg.Listen.SyncUploadFields()

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: cfg}),
		Manager:    &fakeMonitor{cfg: cfg},
	})
	driver := openHeadlessSized(t, m, 760, 520)

	for _, tc := range []struct {
		tab  string
		want string
	}{
		{"监控台", "运行目录与接口"},
		{"识别调试", "单图识别调试"},
		{"配置管理", "目录监听与远程上传"},
		{"实时日志", "实时日志"},
	} {
		clickExactControl(t, driver, tc.tab)
		if !hasText(driver, tc.want) {
			t.Fatalf("narrow 760x520 tab %q missing expected text %q", tc.tab, tc.want)
		}
	}
}

func TestNoEngineLibraryJargonVisibleAcrossTabs(t *testing.T) {
	cfg := config.Default()
	mon := &fakeMonitor{
		stats: service.Stats{Total: 2, Success: 2},
		records: []service.TaskRecord{
			{ID: "j1", TraceID: "tj1", FileName: "a.jpg", RecognizedCode: "QR1", Engine: "WeChatQRCode", Status: service.StatusSuccess, DurationMS: 12, Timestamp: time.Now()},
			{ID: "j2", TraceID: "tj2", FileName: "b.jpg", RecognizedCode: "123_B", Engine: "ZXing", Status: service.StatusSuccess, DurationMS: 18, Timestamp: time.Now()},
		},
	}
	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: cfg, Monitor: mon}),
		Manager:    mon,
	})
	driver := openHeadlessSized(t, m, 1040, 1200)

	for _, tab := range []string{"监控台", "识别调试", "配置管理", "实时日志"} {
		clickExactControl(t, driver, tab)
		if hasText(driver, "WeChatQRCode") || hasText(driver, "ZXing") {
			t.Fatalf("tab %q leaked technical engine library name", tab)
		}
	}
}

func TestRecordAndLogRowExpandAndCopy(t *testing.T) {
	mon := &fakeMonitor{
		stats: service.Stats{Total: 1, Success: 1},
		records: []service.TaskRecord{
			{ID: "e1", TraceID: "tr-exp-1", FileName: "doc.jpg", RecognizedCode: "CODE-88", Engine: "WeChatQRCode", Status: service.StatusSuccess, DurationMS: 33, Timestamp: time.Now()},
		},
	}
	ring := logging.NewRingBuffer(10)
	ring.Append(logging.Entry{Time: time.Now(), Level: slog.LevelWarn, TraceID: "tr-log-1", Message: "上传重试中", Attrs: "retry=2"})
	plat := &fakePlatform{}

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: config.Default(), Monitor: mon}),
		Manager:    mon,
		LogBuffer:  ring,
		Platform:   plat,
	})
	driver := openHeadlessSized(t, m, 1040, 1200)

	clickExactControl(t, driver, "处理记录:e1")
	if err := driver.Advance(250 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !m.expandedRecords["e1"] {
		t.Fatal("expected record e1 expanded after click")
	}
	if !hasText(driver, "二维码识别") || hasText(driver, "WeChatQRCode") {
		t.Fatal("expected expanded record to show 二维码识别 without library name")
	}
	clickExactControl(t, driver, "复制记录:e1")
	if len(plat.copiedTexts) != 1 || !strings.Contains(plat.copiedTexts[0], "CODE-88") {
		t.Fatalf("expected copied record details, got %v", plat.copiedTexts)
	}

	clickExactControl(t, driver, "实时日志")
	clickExactControl(t, driver, "日志详情:0")
	if err := driver.Advance(250 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !m.expandedLogs[0] {
		t.Fatal("expected log row 0 expanded after click")
	}
	clickExactControl(t, driver, "复制日志:0")
	if len(plat.copiedTexts) != 2 || !strings.Contains(plat.copiedTexts[1], "retry=2") {
		t.Fatalf("expected copied log details, got %v", plat.copiedTexts)
	}
}

func TestSettingsResetRequiresInlineConfirmation(t *testing.T) {
	cfg := config.Default()
	cfg.Listen.UploadHost = "10.0.0.9"
	_ = cfg.Listen.SyncUploadFields()
	mon := &fakeMonitor{}

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{
			Config:     cfg,
			ConfigPath: filepath.Join(t.TempDir(), "config.toml"),
			Monitor:    mon,
			SaveConfig: config.Save,
		}),
		Manager: mon,
	})
	driver := openHeadlessSized(t, m, 1040, 1200)

	clickExactControl(t, driver, "配置管理")
	clickExactControl(t, driver, "恢复默认参数")
	if !m.settings.resetConfirmOpen || mon.updatedCfg != nil {
		t.Fatal("expected first click on 恢复默认参数 to show inline confirmation without resetting")
	}
	clickExactControl(t, driver, "取消恢复默认")
	if m.settings.resetConfirmOpen || m.settings.uploadHost != "10.0.0.9" {
		t.Fatal("expected cancel to preserve existing settings")
	}
	clickExactControl(t, driver, "恢复默认参数")
	clickExactControl(t, driver, "确认恢复默认")
	if mon.updatedCfg == nil || mon.updatedCfg.Listen.UploadHost != "" {
		t.Fatalf("expected confirmed reset to clear upload host, got %+v", mon.updatedCfg)
	}
}

func TestDangerButtonSolidRedAndEngineTypePillAndShortTIDCopy(t *testing.T) {
	// 1. Verify Danger button recipe produces solid red fill with white text in light and dark themes.
	for _, dark := range []bool{false, true} {
		look := microsButtonRecipe(themeForMode(dark), style.VariantDanger, gfx.State{})
		if !look.Filled || look.Background != gfx.RGB(220, 38, 38) || look.Foreground != gfx.RGB(255, 255, 255) {
			t.Fatalf("dark=%v: expected solid red danger button with white ink, got %+v", dark, look)
		}
	}

	// 2. Verify unexpanded record rows show 二维码/一维码 pills and compact expanded detail.
	mon := &fakeMonitor{
		stats: service.Stats{Total: 2, Success: 2},
		records: []service.TaskRecord{
			{ID: "q1", TraceID: "6576dcca39aab97a", FileName: "qr.jpg", RecognizedCode: "QR-01", Engine: "qrcode", Status: service.StatusSuccess, DurationMS: 21, Timestamp: time.Now()},
			{ID: "b1", TraceID: "abcdef1234567890", FileName: "bar.png", RecognizedCode: "123_B", Engine: "barcode", Status: service.StatusSuccess, DurationMS: 18, Timestamp: time.Now()},
		},
	}
	ring := logging.NewRingBuffer(10)
	ring.Append(logging.Entry{Time: time.Now(), Level: slog.LevelInfo, TraceID: "6576dcca39aab97a", Message: "上传成功"})
	plat := &fakePlatform{}

	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: config.Default(), Monitor: mon}),
		Manager:    mon,
		LogBuffer:  ring,
		Platform:   plat,
	})
	driver := openHeadlessSized(t, m, 760, 900)

	if !hasText(driver, "二维码") || !hasText(driver, "一维码") {
		t.Fatal("expected unexpanded record rows to display 二维码 and 一维码 pills")
	}

	// Verify 760x520 stat cards are arranged symmetrically as 3 + 3 rows.
	rowYs := map[int]int{}
	for _, lbl := range []string{"总处理说明", "打开上传成功目录", "打开上传失败目录", "打开识别异常目录", "队列待处理说明", "打开目录剩余目录"} {
		r, ok := findHitBounds(driver, lbl)
		if !ok {
			t.Fatalf("missing stat card hit %q", lbl)
		}
		rowYs[int(r.Y)]++
	}
	if len(rowYs) != 2 {
		t.Fatalf("expected 2 rows (3+3) at 760x520, got row Y counts: %v", rowYs)
	}
	for y, cnt := range rowYs {
		if cnt != 3 {
			t.Fatalf("expected 3 cards in row Y=%d at 760x520, got %d (%v)", y, cnt, rowYs)
		}
	}

	// 3. Verify logs show 8-char TraceID without brackets and copy icon copies full 16-char TID without expanding.
	clickExactControl(t, driver, "实时日志")
	if !hasText(driver, "6576dcca") {
		t.Fatal("expected 8-char short trace ID 6576dcca visible")
	}
	if hasText(driver, "[6576dcca") {
		t.Fatal("expected brackets removed around short trace ID")
	}
	clickExactControl(t, driver, "复制TID:0")
	if len(plat.copiedTexts) != 1 || plat.copiedTexts[0] != "6576dcca39aab97a" {
		t.Fatalf("expected full trace ID copied, got %v", plat.copiedTexts)
	}
	if m.expandedLogs[0] {
		t.Fatal("expected clicking copy TID icon not to expand log row")
	}
}
