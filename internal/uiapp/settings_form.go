package uiapp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/inputnumber"

	"micros-scan/internal/appctrl"
	"micros-scan/internal/config"
)

type settingsCategory uint8

const (
	settingsCatListen settingsCategory = iota
	settingsCatWorker
	settingsCatHTTP
	settingsCatDesktop
)

type uploadTestState struct {
	mu      sync.Mutex
	seq     uint64
	busy    bool
	hasRes  bool
	ok      bool
	message string
}

type intControlSpec struct {
	label          string
	min, max, step float64
}

var (
	specPollIntervalMS     = intControlSpec{label: "轮询间隔", min: 100, max: 600000, step: 500}
	specUploadRetryCount   = intControlSpec{label: "上传重试次数", min: 0, max: 20, step: 1}
	specConnectTimeoutMS   = intControlSpec{label: "连接超时", min: 100, max: 60000, step: 500}
	specReadTimeoutMS      = intControlSpec{label: "读取超时", min: 500, max: 120000, step: 500}
	specStableCheckDelayMS = intControlSpec{label: "稳定检测间隔", min: 0, max: 10000, step: 100}
	specStableCheckRetries = intControlSpec{label: "稳定检测次数", min: 0, max: 100, step: 1}
	specConcurrency        = intControlSpec{label: "并发 Worker 数", min: 1, max: 64, step: 1}
	specQueueSize          = intControlSpec{label: "队列容量", min: 10, max: 10000, step: 50}
	specShutdownWaitSec    = intControlSpec{label: "停机等待", min: 0, max: 300, step: 5}
	specHTTPPort           = intControlSpec{label: "监听端口", min: 1, max: 65535, step: 1}
	specHTTPMaxFileMB      = intControlSpec{label: "单图上限", min: 1, max: 200, step: 1}
	specLogMaxSizeMB       = intControlSpec{label: "单文件上限", min: 1, max: 2048, step: 10}
	specLogMaxAgeDays      = intControlSpec{label: "日志保留天数", min: 0, max: 3650, step: 5}
)

type settingsForm struct {
	activeCategory     settingsCategory
	searchQuery        string
	advancedListenOpen bool
	extEditOpen        bool
	resetConfirmOpen   bool

	allowedExtDraft string
	uploadTest      uploadTestState

	uploadHost          string
	uploadPort          string
	uploadPath          string
	remoteSavePath      string
	readPath            string
	backPath            string
	pollIntervalMS      float64
	scanExistingOnStart bool
	stableCheckDelayMS  float64
	stableCheckRetries  float64
	uploadRetryCount    float64
	connectTimeoutMS    float64
	readTimeoutMS       float64
	allowedExtensions   string

	qr      config.QRCodeConfig
	barcode config.BarcodeConfig

	concurrency     float64
	queueSize       float64
	shutdownWaitSec float64

	httpEnabled     bool
	httpHost        string
	httpPort        float64
	httpContextPath string
	httpMaxFileMB   float64

	autoStart      bool
	startMinimized bool
	minimizeToTray bool
	darkMode       bool

	logDir        string
	logLevel      string
	logMaxSizeMB  float64
	logMaxAgeDays float64

	// Retained Viva inputnumber controls (must not be copied after first paint).
	numPollIntervalMS     *inputnumber.InputNumber
	numUploadRetryCount   *inputnumber.InputNumber
	numConnectTimeoutMS   *inputnumber.InputNumber
	numReadTimeoutMS      *inputnumber.InputNumber
	numStableCheckDelayMS *inputnumber.InputNumber
	numStableCheckRetries *inputnumber.InputNumber
	numConcurrency        *inputnumber.InputNumber
	numQueueSize          *inputnumber.InputNumber
	numShutdownWaitSec    *inputnumber.InputNumber
	numHTTPPort           *inputnumber.InputNumber
	numHTTPMaxFileMB      *inputnumber.InputNumber
	numLogMaxSizeMB       *inputnumber.InputNumber
	numLogMaxAgeDays      *inputnumber.InputNumber
}

func newIntStepper(label string, minVal, maxVal, step float64) *inputnumber.InputNumber {
	return inputnumber.New().
		Min(minVal).
		Max(maxVal).
		Step(step).
		Precision(0).
		ButtonLabels("减少"+label, "增加"+label)
}

func (f *settingsForm) initControls() {
	if f.numPollIntervalMS != nil {
		return
	}
	for _, b := range []struct {
		dst  **inputnumber.InputNumber
		spec intControlSpec
	}{
		{&f.numPollIntervalMS, specPollIntervalMS},
		{&f.numUploadRetryCount, specUploadRetryCount},
		{&f.numConnectTimeoutMS, specConnectTimeoutMS},
		{&f.numReadTimeoutMS, specReadTimeoutMS},
		{&f.numStableCheckDelayMS, specStableCheckDelayMS},
		{&f.numStableCheckRetries, specStableCheckRetries},
		{&f.numConcurrency, specConcurrency},
		{&f.numQueueSize, specQueueSize},
		{&f.numShutdownWaitSec, specShutdownWaitSec},
		{&f.numHTTPPort, specHTTPPort},
		{&f.numHTTPMaxFileMB, specHTTPMaxFileMB},
		{&f.numLogMaxSizeMB, specLogMaxSizeMB},
		{&f.numLogMaxAgeDays, specLogMaxAgeDays},
	} {
		*b.dst = newIntStepper(b.spec.label, b.spec.min, b.spec.max, b.spec.step)
	}
}

func (f *settingsForm) loadFromConfig(c *config.Config) {
	cp := c.Clone()
	_ = cp.Listen.SyncUploadFields()

	f.uploadHost = cp.Listen.UploadHost
	if cp.Listen.UploadPort > 0 {
		f.uploadPort = strconv.Itoa(cp.Listen.UploadPort)
	} else {
		f.uploadPort = ""
	}
	f.uploadPath = cp.Listen.UploadPath
	f.remoteSavePath = cp.Listen.RemoteSavePath
	f.readPath = cp.Listen.ReadPath
	f.backPath = cp.Listen.BackPath
	f.pollIntervalMS = float64(cp.Listen.PollIntervalMS)
	f.scanExistingOnStart = cp.Listen.ScanExistingOnStart
	f.stableCheckDelayMS = float64(cp.Listen.StableCheckDelayMS)
	f.stableCheckRetries = float64(cp.Listen.StableCheckRetries)
	f.uploadRetryCount = float64(cp.Listen.UploadRetryCount)
	f.connectTimeoutMS = float64(cp.Listen.ConnectTimeoutMS)
	f.readTimeoutMS = float64(cp.Listen.ReadTimeoutMS)
	f.allowedExtensions = strings.Join(cp.Listen.AllowedExtensions, ", ")

	f.qr = cp.QRCode
	f.barcode = cp.Barcode

	f.concurrency = float64(cp.Worker.Concurrency)
	f.queueSize = float64(cp.Worker.QueueSize)
	f.shutdownWaitSec = float64(cp.Worker.ShutdownWaitSec)

	f.httpEnabled = cp.HTTP.Enabled
	f.httpHost = cp.HTTP.Host
	f.httpPort = float64(cp.HTTP.Port)
	f.httpContextPath = cp.HTTP.ContextPath
	f.httpMaxFileMB = float64(cp.HTTP.MaxFileMB)

	f.autoStart = cp.App.AutoStart
	f.startMinimized = cp.App.StartMinimized
	f.minimizeToTray = cp.App.MinimizeToTray
	f.darkMode = cp.App.DarkMode

	f.logDir = cp.Logging.Dir
	f.logLevel = cp.Logging.Level
	f.logMaxSizeMB = float64(cp.Logging.MaxSizeMB)
	f.logMaxAgeDays = float64(cp.Logging.MaxAgeDays)
}

func (f *settingsForm) toConfig(base *config.Config) (*config.Config, error) {
	next := base.Clone()
	next.Listen.UploadURL = ""
	next.Listen.UploadHost = strings.TrimSpace(f.uploadHost)
	if rawPort := strings.TrimSpace(f.uploadPort); rawPort != "" {
		port, perr := strconv.Atoi(rawPort)
		if perr != nil {
			return nil, fmt.Errorf("远程上传端口必须是整数: %q", rawPort)
		}
		if port < 1 || port > 65535 {
			return nil, fmt.Errorf("远程上传端口必须在 1-65535 之间，当前为 %d", port)
		}
		next.Listen.UploadPort = port
	} else {
		next.Listen.UploadPort = 0
	}
	next.Listen.UploadPath = strings.TrimSpace(f.uploadPath)
	next.Listen.RemoteSavePath = strings.TrimSpace(f.remoteSavePath)
	next.Listen.ReadPath = strings.TrimSpace(f.readPath)
	next.Listen.BackPath = strings.TrimSpace(f.backPath)
	next.Listen.ScanExistingOnStart = f.scanExistingOnStart

	next.Listen.PollIntervalMS = int(math.Round(f.pollIntervalMS))
	next.Listen.StableCheckDelayMS = int(math.Round(f.stableCheckDelayMS))
	next.Listen.StableCheckRetries = int(math.Round(f.stableCheckRetries))
	next.Listen.UploadRetryCount = int(math.Round(f.uploadRetryCount))
	next.Listen.ConnectTimeoutMS = int(math.Round(f.connectTimeoutMS))
	next.Listen.ReadTimeoutMS = int(math.Round(f.readTimeoutMS))
	next.Listen.AllowedExtensions = splitCSV(f.allowedExtensions)

	next.QRCode = f.qr
	next.Barcode = f.barcode
	next.Barcode.Formats = append([]string(nil), f.barcode.Formats...)

	next.Worker.Concurrency = int(math.Round(f.concurrency))
	next.Worker.QueueSize = int(math.Round(f.queueSize))
	next.Worker.ShutdownWaitSec = int(math.Round(f.shutdownWaitSec))

	next.HTTP.Enabled = f.httpEnabled
	next.HTTP.Host = strings.TrimSpace(f.httpHost)
	next.HTTP.ContextPath = strings.TrimSpace(f.httpContextPath)
	next.HTTP.Port = int(math.Round(f.httpPort))
	next.HTTP.MaxFileMB = int(math.Round(f.httpMaxFileMB))

	next.App.AutoStart = f.autoStart
	next.App.StartMinimized = f.startMinimized
	next.App.MinimizeToTray = f.minimizeToTray
	next.App.DarkMode = f.darkMode

	next.Logging.Dir = strings.TrimSpace(f.logDir)
	next.Logging.Level = strings.TrimSpace(f.logLevel)
	next.Logging.MaxSizeMB = int(math.Round(f.logMaxSizeMB))
	next.Logging.MaxAgeDays = int(math.Round(f.logMaxAgeDays))

	if err := next.Validate(); err != nil {
		return nil, err
	}
	return next, nil
}

func (f *settingsForm) uploadURLPreview() string {
	u, err := f.buildCurrentUploadURL()
	if err != nil {
		return "地址格式异常: " + err.Error()
	}
	if u != "" {
		return "当前拼接地址: " + u + "（仅 HTTP 200 视为成功）"
	}
	return "请填写 IP / 主机、端口与路径，自动拼接为 http(s)://IP:端口/路径（仅 HTTP 200 视为成功）"
}

func (f *settingsForm) buildCurrentUploadURL() (string, error) {
	port := 0
	if rawPort := strings.TrimSpace(f.uploadPort); rawPort != "" {
		v, err := strconv.Atoi(rawPort)
		if err != nil {
			return "", fmt.Errorf("端口格式错误: %q（需为 1-65535 的整数）", rawPort)
		}
		if v < 1 || v > 65535 {
			return "", fmt.Errorf("端口超出范围: %d（需在 1-65535 之间）", v)
		}
		port = v
	}
	return config.BuildUploadURL(f.uploadHost, port, f.uploadPath)
}

func (m *Model) resetUploadTestState() {
	m.settings.uploadTest.mu.Lock()
	m.settings.uploadTest.seq++
	m.settings.uploadTest.busy = false
	m.settings.uploadTest.hasRes = false
	m.settings.uploadTest.ok = false
	m.settings.uploadTest.message = ""
	m.settings.uploadTest.mu.Unlock()
}

func (m *Model) snapshotUploadTestState() (busy, hasRes, ok bool, message string) {
	m.settings.uploadTest.mu.Lock()
	defer m.settings.uploadTest.mu.Unlock()
	return m.settings.uploadTest.busy, m.settings.uploadTest.hasRes, m.settings.uploadTest.ok, m.settings.uploadTest.message
}

func (m *Model) triggerUploadURLTest() {
	targetURL, err := m.settings.buildCurrentUploadURL()
	if err != nil {
		m.settings.uploadTest.mu.Lock()
		m.settings.uploadTest.seq++
		m.settings.uploadTest.busy = false
		m.settings.uploadTest.hasRes = true
		m.settings.uploadTest.ok = false
		m.settings.uploadTest.message = err.Error()
		m.settings.uploadTest.mu.Unlock()
		return
	}
	if strings.TrimSpace(targetURL) == "" {
		m.settings.uploadTest.mu.Lock()
		m.settings.uploadTest.seq++
		m.settings.uploadTest.busy = false
		m.settings.uploadTest.hasRes = true
		m.settings.uploadTest.ok = false
		m.settings.uploadTest.message = "请先填写远程上传 IP / 主机"
		m.settings.uploadTest.mu.Unlock()
		return
	}

	m.settings.uploadTest.mu.Lock()
	if m.settings.uploadTest.busy {
		m.settings.uploadTest.mu.Unlock()
		return
	}
	m.settings.uploadTest.seq++
	seq := m.settings.uploadTest.seq
	m.settings.uploadTest.busy = true
	m.settings.uploadTest.hasRes = true
	m.settings.uploadTest.ok = false
	m.settings.uploadTest.message = "正在测试连接..."
	m.settings.uploadTest.mu.Unlock()

	connTimeout := time.Duration(int(math.Round(m.settings.connectTimeoutMS))) * time.Millisecond
	readTimeout := time.Duration(int(math.Round(m.settings.readTimeoutMS))) * time.Millisecond
	if connTimeout <= 0 {
		connTimeout = time.Second
	}
	if readTimeout <= 0 {
		readTimeout = 5 * time.Second
	}
	tester := m.deps.TestUploadURL
	invalidate := m.deps.OnInvalidate

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), connTimeout+readTimeout+time.Second)
		defer cancel()

		res, testErr := tester(ctx, targetURL, connTimeout, readTimeout)

		m.settings.uploadTest.mu.Lock()
		if m.settings.uploadTest.seq == seq {
			m.settings.uploadTest.busy = false
			m.settings.uploadTest.hasRes = true
			if testErr != nil {
				m.settings.uploadTest.ok = false
				m.settings.uploadTest.message = testErr.Error()
			} else {
				m.settings.uploadTest.ok = true
				m.settings.uploadTest.message = res.Message
			}
		}
		m.settings.uploadTest.mu.Unlock()

		if invalidate != nil {
			invalidate()
		}
	}()
}

func formatEngineDisplay(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "qrcode", "wechatqrcode", "qr":
		return "二维码识别"
	case "barcode", "zxing":
		return "条码识别"
	default:
		return "自动识别"
	}
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (m *Model) pickDirectoryAfterPaint(title string, target *string, errPrefix string) {
	if m.dialogBusy {
		return
	}
	initial := *target
	ui.After(func() {
		if m.dialogBusy {
			return
		}
		m.dialogBusy = true
		defer func() { m.dialogBusy = false }()

		dir, err := m.deps.Platform.PickDirectory(title, initial)
		if err != nil {
			if err != app.ErrCanceled {
				m.setBanner(errPrefix+": "+err.Error(), true)
			}
			return
		}
		if strings.TrimSpace(dir) != "" {
			*target = dir
			m.saveSettings(false)
		}
	})
}

func (m *Model) saveSettings(resetDefault bool) {
	baseCfg := m.activeConfig()
	next, err := m.settings.toConfig(baseCfg)
	if err != nil {
		m.setBanner("配置校验失败: "+err.Error(), true)
		return
	}
	applied, err := m.deps.Controller.ApplyConfig(next)
	if err != nil {
		var applyErr *appctrl.ApplyError
		cur := m.activeConfig()
		if errors.As(err, &applyErr) {
			switch applyErr.Stage {
			case appctrl.StageValidate:
				m.setBanner("配置校验失败: "+applyErr.Err.Error(), true)
			case appctrl.StageAutoStart:
				if resetDefault && cur != nil {
					m.settings.loadFromConfig(cur)
				} else if cur != nil {
					m.settings.autoStart = cur.App.AutoStart
				}
				m.setBanner("设置开机自动启动失败: "+applyErr.Err.Error(), true)
			case appctrl.StageSave:
				if resetDefault && cur != nil {
					m.settings.loadFromConfig(cur)
				} else if cur != nil {
					m.settings.autoStart = cur.App.AutoStart
				}
				m.setBanner("保存配置文件失败: "+applyErr.Err.Error(), true)
			default:
				m.setBanner("保存配置文件失败: "+applyErr.Err.Error(), true)
			}
			return
		}
		m.setBanner("保存配置文件失败: "+err.Error(), true)
		return
	}

	m.setDarkMode(applied.App.DarkMode)
	if m.deps.Manager != nil && m.deps.Manager.Running() && resetDefault {
		m.setBanner("已恢复默认参数并保存；监听目录或并发线程调整将在下次重启监控后生效", false)
		return
	}
	if resetDefault {
		m.setBanner("已恢复默认参数并保存至 "+m.deps.Controller.ConfigPath(), false)
		return
	}
	if m.bannerIsErr {
		m.setBanner("", false)
	}
}
