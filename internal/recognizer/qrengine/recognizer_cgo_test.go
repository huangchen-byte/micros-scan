//go:build native_engine

package qrengine

import (
	"path/filepath"
	"testing"

	"micros-scan/internal/recognizer"
)

func TestEngineRealSample(t *testing.T) {
	samplePath := filepath.Join("..", "..", "httpserver", "sample", "sample_qrcode.png")
	img, err := recognizer.DecodeImageFile(samplePath)
	if err != nil {
		t.Fatalf("decode sample image: %v", err)
	}

	rec := NewRecognizer(Options{
		Enabled:  true,
		PoolSize: 2,
	})
	defer rec.Close()

	if !rec.Available() {
		t.Fatalf("expected native QR engine available: %s", rec.StatusMessage())
	}

	results, err := rec.DecodeAllWithPoints(img)
	if err != nil {
		t.Fatalf("DecodeAllWithPoints failed: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected at least 1 QR code in sample image")
	}
	dedup := recognizer.Deduplicate(results)
	if len(dedup) == 0 || dedup[0].Text == "" {
		t.Fatalf("unexpected deduplicated results: %+v", dedup)
	}
}
