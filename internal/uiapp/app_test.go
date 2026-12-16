package uiapp

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/oned"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"micros-scan/internal/config"
	"micros-scan/internal/logging"
	"micros-scan/internal/recognizer"
	"micros-scan/internal/recognizer/barcode"
	"micros-scan/internal/service"
)

type fakeMonitor struct {
	mu         sync.Mutex
	running    bool
	records    []service.TaskRecord
	stats      service.Stats
	retriedID  string
	updatedCfg *config.Config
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

func (f *fakeMonitor) Snapshot() ([]service.TaskRecord, service.Stats) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]service.TaskRecord, len(f.records))
	copy(out, f.records)
	return out, f.stats
}

func (f *fakeMonitor) RetryRecord(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.retriedID = id
	for i := range f.records {
		if f.records[i].ID == id {
			f.records[i].Status = service.StatusSuccess
			f.records[i].ErrorMsg = ""
			f.stats.Failed--
			f.stats.Success++
		}
	}
	return nil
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

func openHeadless(t *testing.T, m *Model) *app.Driver {
	t.Helper()
	page := ui.NewPage(ui.PageConfig{View: m.Page})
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

	m := NewModel(Deps{
		Config:  cfg,
		Manager: mon,
	})
	driver := openHeadless(t, m)

	if !hasLabel(driver, "监控已停止") {
		t.Fatal("expected initial badge 监控已停止")
	}

	clickControl(t, driver, "开始监控")
	if !hasLabel(driver, "监控运行中") || !mon.Running() {
		t.Fatal("expected monitor running after clicking 开始监控")
	}
	if hasLabel(driver, "关闭提示") {
		t.Fatal("expected no informational banner after starting monitor")
	}

	// Hovering a recent task record must display full record details in tooltip.
	hoverControl(t, driver, "处理记录:rec-1")
	if got := activeTooltipText(driver); !strings.Contains(got, "scan1.png") || !strings.Contains(got, "http 500") || !strings.Contains(got, "TID:abcd1234") {
		t.Fatalf("expected full record tooltip on hover, got %q", got)
	}

	clickControl(t, driver, "重试")
	if mon.retriedID != "rec-1" {
		t.Fatalf("expected retry triggered for rec-1, got %q", mon.retriedID)
	}
	if hasLabel(driver, "已重新提交任务") || hasLabel(driver, "关闭提示") {
		t.Fatal("expected no informational banner after retrying record")
	}

	clickControl(t, driver, "停止监控")
	if !hasLabel(driver, "监控已停止") || mon.Running() {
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
		Config:   cfg,
		Manager:  &fakeMonitor{},
		Pipeline: pipeline,
		HTTP:     httpCtrl,
		Platform: plat,
	})
	driver := openHeadless(t, m)

	clickControl(t, driver, "识别调试")
	if !hasLabel(driver, "单图识别调试") {
		t.Fatal("expected debug tab view")
	}

	clickControl(t, driver, "启动 HTTP 服务")
	if !httpCtrl.Running() || !hasLabel(driver, "HTTP 调试开启") {
		t.Fatal("expected local HTTP server started")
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
		Config:     cfg,
		ConfigPath: cfgPath,
		Manager:    mon,
		Platform:   plat,
		SaveConfig: func(p string, c *config.Config) error {
			savedPath = p
			saveCount++
			return config.Save(p, c)
		},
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
	if reloaded.Barcode.X != 123 || reloaded.QRCode.ModelDir != cfg.QRCode.ModelDir {
		t.Fatalf("expected hidden QRCode/Barcode settings preserved across auto-save, got barcode.x=%d model_dir=%q", reloaded.Barcode.X, reloaded.QRCode.ModelDir)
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

	// Clicking 恢复默认参数 restores defaults and auto-saves immediately.
	clickControl(t, driver, "恢复默认参数")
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

	// Switch to 性能与模型 via left sidebar and verify worker controls + read-only model path card.
	clickControl(t, driver, "性能与模型")
	if !hasText(driver, "并发 Worker 数") || !hasText(driver, "model落盘路径") || !hasText(driver, def.QRCode.ModelDir) {
		t.Fatalf("expected worker controls and read-only model path %q in 性能与模型 category", def.QRCode.ModelDir)
	}

	// Switch to HTTP 调试服务 and verify conditional visibility of sub-settings.
	clickControl(t, driver, "HTTP 调试服务")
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

	// Switch to 桌面与日志 via left sidebar, test segmented choice (日志级别) and switch (启动应用时自动开始监控).
	clickControl(t, driver, "桌面与日志")
	clickControl(t, driver, "WARN")
	if mon.updatedCfg.Logging.Level != "warn" {
		t.Fatalf("expected logging.level updated to warn via segmented control, got %q", mon.updatedCfg.Logging.Level)
	}
	clickControl(t, driver, "启动应用时自动开始监控")
	if mon.updatedCfg.App.AutoStartMonitor != false {
		t.Fatalf("expected app.auto_start_monitor toggled to false via switch, got %v", mon.updatedCfg.App.AutoStartMonitor)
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
		Config:    config.Default(),
		Manager:   &fakeMonitor{},
		LogBuffer: ring,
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
		Config:  config.Default(),
		Manager: &fakeMonitor{},
	})
	page := ui.NewPage(ui.PageConfig{View: m.Page})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{
		Title:          "Micros Scan",
		Width:          1040,
		Height:         700,
		WindowMode:     app.WindowCustomTitlebar,
		TitlebarHeight: TitlebarHeight,
		WindowControls: WindowControlsStyle,
	}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)

	snap := driver.Snapshot()
	if !hasText(driver, "Micros Scan") {
		t.Fatal("expected app title rendered in custom titlebar")
	}
	if !hasLabel(driver, "监控已停止") {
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
		if strings.Contains(label.Value, "HTTP 调试关闭") {
			if label.Bounds.X+label.Bounds.Width > minControlX {
				t.Fatalf("expected header badge %q clear of window controls (badge right=%v, controls left=%v)", label.Value, label.Bounds.X+label.Bounds.Width, minControlX)
			}
		}
	}
}
