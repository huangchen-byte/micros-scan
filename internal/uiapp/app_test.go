package uiapp

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

func openHeadless(t *testing.T, m *Model) *app.Driver {
	t.Helper()
	page := ui.NewPage(ui.PageConfig{View: m.Page})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 720, Height: 480}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return driver
}

func clickControl(t *testing.T, driver *app.Driver, prefix string) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if strings.HasPrefix(hit.Label, prefix) {
			b := hit.Bounds
			if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no control starting with %q on screen", prefix)
}

func hasLabel(driver *app.Driver, want string) bool {
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, want) {
			return true
		}
	}
	return false
}

func TestStartScanIncrementsCount(t *testing.T) {
	driver := openHeadless(t, NewModel())
	if !hasLabel(driver, "Start Scan (0)") {
		t.Fatal("expected initial button label to show 0")
	}
	clickControl(t, driver, "Start Scan")
	if !hasLabel(driver, "Start Scan (1)") {
		t.Fatal("expected button label to increment to 1 after click")
	}
}
