package wechat

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

func TestEnsureModelsAndASCIIFallbackWithNonASCIIAndLongPaths(t *testing.T) {
	longSeg := strings.Repeat("扫码模型目录测试_", 8)
	nonASCIIDir := filepath.Join(t.TempDir(), "中文目录_日本語", longSeg)
	paths, err := EnsureModels(nonASCIIDir)
	if err != nil {
		t.Fatalf("EnsureModels on non-ASCII/long dir failed: %v", err)
	}
	for i, p := range paths {
		info, statErr := os.Stat(p)
		if statErr != nil || info.Size() == 0 {
			t.Fatalf("model[%d] %s invalid: err=%v", i, p, statErr)
		}
	}

	shortOrOrig := resolveShortASCIIModelPaths(paths)
	for i, p := range shortOrOrig {
		if _, statErr := os.Stat(p); statErr != nil {
			t.Fatalf("resolved model[%d] %s stat failed: %v", i, p, statErr)
		}
	}

	staged, ok, err := stageASCIIFallbackModelPaths(paths)
	if runtime.GOOS == "windows" {
		if err != nil || !ok {
			t.Fatalf("expected Windows stageASCIIFallbackModelPaths to succeed: ok=%v err=%v", ok, err)
		}
		t.Cleanup(func() {
			_ = os.RemoveAll(filepath.Dir(staged[0]))
		})
		for i, p := range staged {
			for j := 0; j < len(p); j++ {
				if p[j] < 0x20 || p[j] >= 0x7f {
					t.Fatalf("staged path[%d] %q contains non-ASCII byte 0x%02x", i, p, p[j])
				}
			}
			if len(p) >= 240 {
				t.Fatalf("staged path[%d] %q too long (%d)", i, p, len(p))
			}
			info, statErr := os.Stat(p)
			if statErr != nil || info.Size() == 0 {
				t.Fatalf("staged model[%d] %s invalid: err=%v", i, p, statErr)
			}
		}
	} else if err != nil || ok {
		t.Fatalf("expected non-Windows stageASCIIFallbackModelPaths no-op, got ok=%v err=%v", ok, err)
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
		ModelDir: filepath.Join(t.TempDir(), "中文扫码模型目录", "子目录"),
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
