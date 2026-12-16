package main

import (
	"log"

	"micros-scan/internal/uiapp"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

func main() {
	m := uiapp.NewModel()
	cfg := app.Config{
		Title:  "Micros Scan",
		Width:  720,
		Height: 480,
	}
	if err := desktop.Run(cfg, ui.PageConfig{View: m.Page}); err != nil {
		log.Fatal(err)
	}
}
