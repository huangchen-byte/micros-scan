package wechat

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"micros-scan/internal/recognizer"
)

func TestBridgeStructLayoutMatchesCABI(t *testing.T) {
	if got := unsafe.Sizeof(wqrItem{}); got != 48 {
		t.Fatalf("expected sizeof(wqrItem)=48, got %d", got)
	}
	if got := unsafe.Offsetof(wqrItem{}.points); got != 8 {
		t.Fatalf("expected offsetof(wqrItem.points)=8, got %d", got)
	}
	if got := unsafe.Offsetof(wqrItem{}.hasPoints); got != 40 {
		t.Fatalf("expected offsetof(wqrItem.hasPoints)=40, got %d", got)
	}
	if got := unsafe.Sizeof(wqrResultList{}); got != 16 {
		t.Fatalf("expected sizeof(wqrResultList)=16, got %d", got)
	}
	if got := unsafe.Offsetof(wqrResultList{}.count); got != 8 {
		t.Fatalf("expected offsetof(wqrResultList.count)=8, got %d", got)
	}
}

func TestEnsureModelsExtractsAndReusesFiles(t *testing.T) {
	dir := t.TempDir()
	paths, err := EnsureModels(dir)
	if err != nil {
		t.Fatalf("EnsureModels failed: %v", err)
	}
	for i, p := range paths {
		info, err := os.Stat(p)
		if err != nil || info.Size() == 0 {
			t.Fatalf("model[%d] %s invalid: err=%v", i, p, err)
		}
	}

	// Modify sentinel file size/content only by writing a tiny marker? Instead verify reuse keeps existing non-empty file intact.
	marker := []byte("custom-existing-model")
	if err := os.WriteFile(paths[0], marker, 0o644); err != nil {
		t.Fatal(err)
	}
	paths2, err := EnsureModels(dir)
	if err != nil {
		t.Fatalf("second EnsureModels failed: %v", err)
	}
	got, err := os.ReadFile(paths2[0])
	if err != nil || string(got) != string(marker) {
		t.Fatalf("expected EnsureModels to reuse non-empty file, got %q", string(got))
	}
}

func TestRecognizerGracefulDegradationWithoutBridge(t *testing.T) {
	t.Setenv("MICROS_SCAN_BRIDGE_LIB", filepath.Join(t.TempDir(), "nonexistent.dll"))
	rec := NewRecognizer(Options{
		Enabled:  true,
		ModelDir: t.TempDir(),
	})
	defer rec.Close()

	if rec.Available() {
		t.Fatal("expected Available() == false when bridge library is missing")
	}
	if rec.StatusMessage() == "" {
		t.Fatal("expected non-empty StatusMessage()")
	}
	if _, err := rec.Decode(nil); err != nil {
		t.Fatalf("Decode(nil) should return nil, got %v", err)
	}
}

func TestWeChatRealSample(t *testing.T) {
	if os.Getenv("MICROS_SCAN_BRIDGE_LIB") == "" {
		t.Skip("MICROS_SCAN_BRIDGE_LIB not set; skipping native WeChatQRCode integration test")
	}

	samplePath := filepath.Join("..", "..", "httpserver", "sample", "sample_qrcode.png")
	img, err := recognizer.DecodeImageFile(samplePath)
	if err != nil {
		t.Fatalf("decode sample image: %v", err)
	}

	rec := NewRecognizer(Options{
		Enabled:  true,
		ModelDir: t.TempDir(),
		PoolSize: 2,
	})
	defer rec.Close()

	if !rec.Available() {
		t.Fatalf("expected WeChatQRCode available: %s", rec.StatusMessage())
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
