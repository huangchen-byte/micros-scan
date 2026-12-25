package uiapp

import (
	"testing"

	"micros-scan/internal/appctrl"
	"micros-scan/internal/config"
)

func TestSettingsHTTPDetailVisibilitySyncInGroupAndSearch(t *testing.T) {
	cfg := config.Default()
	cfg.HTTP.Enabled = false
	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: cfg}),
		Manager:    &fakeMonitor{},
	})
	changed := false
	detailKeywords := []string{"监听端口", "上下文路径", "单图上限", "127.0.0.1"}

	if got := len(settingsItemsFor(m, settingsCatHTTP, settingsGroupHTTPDetail, &changed)); got != 0 {
		t.Fatalf("expected 0 HTTP detail items with httpEnabled=false, got %d", got)
	}
	for _, kw := range detailKeywords {
		if got := len(searchSettingsItems(m, kw, &changed)); got != 0 {
			t.Fatalf("expected search %q to return 0 with httpEnabled=false, got %d", kw, got)
		}
	}
	httpOffCount := len(searchSettingsItems(m, "http", &changed))

	// Headless UI confirms search hides HTTP detail items when disabled.
	driver := openHeadless(t, m)
	clickControl(t, driver, "配置管理")
	m.settings.searchQuery = "监听端口"
	driver.Paint()
	if !hasText(driver, "搜索结果 (0 项)") {
		t.Fatal("expected 搜索结果 (0 项) for 监听端口 when httpEnabled=false")
	}

	m.settings.httpEnabled = true
	if got := len(settingsItemsFor(m, settingsCatHTTP, settingsGroupHTTPDetail, &changed)); got != 4 {
		t.Fatalf("expected 4 HTTP detail items with httpEnabled=true, got %d", got)
	}
	for _, kw := range detailKeywords {
		if got := len(searchSettingsItems(m, kw, &changed)); got != 1 {
			t.Fatalf("expected search %q to return 1 with httpEnabled=true, got %d", kw, got)
		}
	}
	httpOnCount := len(searchSettingsItems(m, "http", &changed))
	if httpOnCount-httpOffCount != 4 {
		t.Fatalf("expected searching 'http' to grow by 4 items when enabled, off=%d on=%d", httpOffCount, httpOnCount)
	}

	driver.Paint()
	if !hasText(driver, "搜索结果 (1 项)") {
		t.Fatal("expected 搜索结果 (1 项) for 监听端口 when httpEnabled=true")
	}
}

func TestSettingsIntControlBoundsMatchConfigValidate(t *testing.T) {
	cases := []struct {
		spec  intControlSpec
		apply func(*config.Config, int)
	}{
		{specPollIntervalMS, func(c *config.Config, v int) { c.Listen.PollIntervalMS = v }},
		{specUploadRetryCount, func(c *config.Config, v int) { c.Listen.UploadRetryCount = v }},
		{specConnectTimeoutMS, func(c *config.Config, v int) { c.Listen.ConnectTimeoutMS = v }},
		{specReadTimeoutMS, func(c *config.Config, v int) { c.Listen.ReadTimeoutMS = v }},
		{specStableCheckDelayMS, func(c *config.Config, v int) { c.Listen.StableCheckDelayMS = v }},
		{specStableCheckRetries, func(c *config.Config, v int) { c.Listen.StableCheckRetries = v }},
		{specConcurrency, func(c *config.Config, v int) { c.Worker.Concurrency = v }},
		{specQueueSize, func(c *config.Config, v int) { c.Worker.QueueSize = v }},
		{specShutdownWaitSec, func(c *config.Config, v int) { c.Worker.ShutdownWaitSec = v }},
		{specHTTPPort, func(c *config.Config, v int) { c.HTTP.Port = v }},
		{specHTTPMaxFileMB, func(c *config.Config, v int) { c.HTTP.MaxFileMB = v }},
		{specLogMaxSizeMB, func(c *config.Config, v int) { c.Logging.MaxSizeMB = v }},
		{specLogMaxAgeDays, func(c *config.Config, v int) { c.Logging.MaxAgeDays = v }},
	}

	for _, tc := range cases {
		for _, edge := range []struct {
			name string
			val  float64
		}{
			{"min", tc.spec.min},
			{"max", tc.spec.max},
		} {
			cfg := config.Default()
			tc.apply(cfg, int(edge.val))
			if err := cfg.Validate(); err != nil {
				t.Errorf("%s %s=%v rejected by config.Validate(): %v", tc.spec.label, edge.name, edge.val, err)
			}
		}
	}
}

func TestSettingsSearchEmptyStateAndEnglishKeyword(t *testing.T) {
	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: config.Default()}),
		Manager:    &fakeMonitor{},
	})
	driver := openHeadless(t, m)
	clickControl(t, driver, "配置管理")

	m.settings.searchQuery = "不存在XYZ"
	driver.Paint()
	if !hasText(driver, "搜索结果 (0 项)") {
		t.Fatal("expected 搜索结果 (0 项) for unmatched query")
	}

	m.settings.searchQuery = "autostart"
	driver.Paint()
	if hasText(driver, "搜索结果 (0 项)") {
		t.Fatal("expected English keyword 'autostart' to match settings")
	}
	if !hasLabel(driver, "开机自动启动") {
		t.Fatal("expected 开机自动启动 in search results for 'autostart'")
	}
}

func TestDebugCropRegionControlsVisibleInViewport(t *testing.T) {
	m := NewModel(Deps{
		Controller: appctrl.New(appctrl.Options{Config: config.Default()}),
		Manager:    &fakeMonitor{},
	})
	driver := openHeadless(t, m)
	clickControl(t, driver, "识别调试")

	for _, mode := range []debugMode{debugModeQRRegion, debugModeBarcode} {
		m.debug.mode = mode
		driver.Paint()
		for _, text := range []string{"裁剪区域 (px)", "起点 X", "起点 Y", "宽度", "高度", "识别结果"} {
			if !hasLabel(driver, text) && !hasText(driver, text) {
				t.Fatalf("mode %s: expected label/text %q to be rendered", mode, text)
			}
		}
		hits := driver.Snapshot().Hits
		for _, hitName := range []string{"裁剪起点 X (px)", "裁剪起点 Y (px)", "裁剪宽度 (px)", "裁剪高度 (px)"} {
			found := false
			for _, h := range hits {
				if h.Label == hitName {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("mode %s: expected hit control %q to be rendered", mode, hitName)
			}
		}
	}
}
