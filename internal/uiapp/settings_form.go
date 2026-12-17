package uiapp

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/inputnumber"

	"micros-scan/internal/config"
	"micros-scan/internal/recognizer/barcode"
)

type settingsCategory uint8

const (
	settingsCatListen settingsCategory = iota
	settingsCatWorker
	settingsCatHTTP
	settingsCatDesktop
)

type settingsForm struct {
	activeCategory     settingsCategory
	searchQuery        string
	advancedListenOpen bool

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
	f.numPollIntervalMS = newIntStepper("轮询间隔", 100, 600000, 500)
	f.numUploadRetryCount = newIntStepper("上传重试次数", 0, 20, 1)
	f.numConnectTimeoutMS = newIntStepper("连接超时", 100, 60000, 500)
	f.numReadTimeoutMS = newIntStepper("读取超时", 500, 120000, 500)
	f.numStableCheckDelayMS = newIntStepper("稳定检测间隔", 0, 10000, 100)
	f.numStableCheckRetries = newIntStepper("稳定检测次数", 0, 100, 1)
	f.numConcurrency = newIntStepper("并发 Worker 数", 1, 64, 1)
	f.numQueueSize = newIntStepper("队列容量", 10, 10000, 50)
	f.numShutdownWaitSec = newIntStepper("停机等待", 0, 300, 5)
	f.numHTTPPort = newIntStepper("监听端口", 1, 65535, 1)
	f.numHTTPMaxFileMB = newIntStepper("单图上限", 1, 200, 1)
	f.numLogMaxSizeMB = newIntStepper("单文件上限", 1, 2048, 10)
	f.numLogMaxAgeDays = newIntStepper("日志保留天数", 0, 3650, 5)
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

func (f *settingsForm) toConfig() (*config.Config, error) {
	next := config.Default()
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
	m.uploadTest.mu.Lock()
	m.uploadTest.seq++
	m.uploadTest.busy = false
	m.uploadTest.hasRes = false
	m.uploadTest.ok = false
	m.uploadTest.message = ""
	m.uploadTest.mu.Unlock()
}

func (m *Model) snapshotUploadTestState() (busy, hasRes, ok bool, message string) {
	m.uploadTest.mu.Lock()
	defer m.uploadTest.mu.Unlock()
	return m.uploadTest.busy, m.uploadTest.hasRes, m.uploadTest.ok, m.uploadTest.message
}

func (m *Model) triggerUploadURLTest() {
	targetURL, err := m.settings.buildCurrentUploadURL()
	if err != nil {
		m.uploadTest.mu.Lock()
		m.uploadTest.seq++
		m.uploadTest.busy = false
		m.uploadTest.hasRes = true
		m.uploadTest.ok = false
		m.uploadTest.message = err.Error()
		m.uploadTest.mu.Unlock()
		return
	}
	if strings.TrimSpace(targetURL) == "" {
		m.uploadTest.mu.Lock()
		m.uploadTest.seq++
		m.uploadTest.busy = false
		m.uploadTest.hasRes = true
		m.uploadTest.ok = false
		m.uploadTest.message = "请先填写远程上传 IP / 主机"
		m.uploadTest.mu.Unlock()
		return
	}

	m.uploadTest.mu.Lock()
	if m.uploadTest.busy {
		m.uploadTest.mu.Unlock()
		return
	}
	m.uploadTest.seq++
	seq := m.uploadTest.seq
	m.uploadTest.busy = true
	m.uploadTest.hasRes = true
	m.uploadTest.ok = false
	m.uploadTest.message = "正在测试连接..."
	m.uploadTest.mu.Unlock()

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

		m.uploadTest.mu.Lock()
		if m.uploadTest.seq == seq {
			m.uploadTest.busy = false
			m.uploadTest.hasRes = true
			if testErr != nil {
				m.uploadTest.ok = false
				m.uploadTest.message = testErr.Error()
			} else {
				m.uploadTest.ok = true
				m.uploadTest.message = res.Message
			}
		}
		m.uploadTest.mu.Unlock()

		if invalidate != nil {
			invalidate()
		}
	}()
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
	next, err := m.settings.toConfig()
	if err != nil {
		m.setBanner("配置校验失败: "+err.Error(), true)
		return
	}
	prevCfg := m.deps.Config
	prevAutoStart := prevCfg != nil && prevCfg.App.AutoStart
	autoStartChanged := prevCfg == nil || next.App.AutoStart != prevAutoStart
	autoStartSynced := false
	if autoStartChanged && m.deps.SetAutoStart != nil {
		if err := m.deps.SetAutoStart(next.App.AutoStart); err != nil {
			if resetDefault && prevCfg != nil {
				m.settings.loadFromConfig(prevCfg)
			} else {
				m.settings.autoStart = prevAutoStart
			}
			m.setBanner("设置开机自动启动失败: "+err.Error(), true)
			return
		}
		autoStartSynced = true
	}
	if err := m.deps.SaveConfig(m.deps.ConfigPath, next); err != nil {
		if autoStartSynced {
			_ = m.deps.SetAutoStart(prevAutoStart)
			if resetDefault && prevCfg != nil {
				m.settings.loadFromConfig(prevCfg)
			} else {
				m.settings.autoStart = prevAutoStart
			}
		}
		m.setBanner("保存配置文件失败: "+err.Error(), true)
		return
	}

	m.deps.Config = next
	m.setDarkMode(next.App.DarkMode)
	if m.deps.OnConfigChange != nil {
		m.deps.OnConfigChange(next)
	}
	if m.deps.Pipeline != nil {
		bar := barcode.NewRecognizer(next.Barcode.Formats, next.Barcode.TryHarder, nil)
		m.deps.Pipeline.UpdateConfig(next, bar)
	}
	if m.deps.Manager != nil {
		m.deps.Manager.UpdateConfig(next)
		if m.deps.Manager.Running() && resetDefault {
			m.setBanner("已恢复默认参数并保存；监听目录或并发线程调整将在下次重启监控后生效", false)
			return
		}
	}
	if resetDefault {
		m.setBanner("已恢复默认参数并保存至 "+m.deps.ConfigPath, false)
		return
	}
	if m.bannerIsErr {
		m.setBanner("", false)
	}
}
