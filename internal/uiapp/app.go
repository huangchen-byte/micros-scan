package uiapp

import (
	"fmt"

	"github.com/vivaui/viva/ui"
)

// Model holds the root UI state for Micros Scan.
type Model struct {
	scanCount int
}

// NewModel returns an initialized root UI model.
func NewModel() *Model {
	return &Model{}
}

// Page declares the root window content. It runs on every repaint and reads
// the current Model state.
func (m *Model) Page() {
	ui.Column().Fill().Pad(24).Gap(12).Children(func() {
		if ui.Button(fmt.Sprintf("Start Scan (%d)", m.scanCount)).Clicked() {
			m.scanCount++
		}
	})
}
