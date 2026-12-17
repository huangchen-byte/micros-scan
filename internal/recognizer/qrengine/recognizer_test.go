package qrengine

import "testing"

func TestLoadModelBuffersDecryptsInMemory(t *testing.T) {
	bufs, err := loadModelBuffers()
	if err != nil {
		t.Fatalf("loadModelBuffers failed: %v", err)
	}
	if len(bufs.detCfg) == 0 || len(bufs.detWeights) == 0 || len(bufs.srCfg) == 0 || len(bufs.srWeights) == 0 {
		t.Fatalf("expected all 4 decrypted model buffers non-empty, got lengths %d %d %d %d",
			len(bufs.detCfg), len(bufs.detWeights), len(bufs.srCfg), len(bufs.srWeights))
	}
}

func TestRecognizerDisabled(t *testing.T) {
	rec := NewRecognizer(Options{Enabled: false})
	defer rec.Close()
	if rec.Available() {
		t.Fatal("expected Available() == false when disabled")
	}
	if rec.StatusMessage() == "" {
		t.Fatal("expected non-empty StatusMessage()")
	}
	if _, err := rec.Decode(nil); err != nil {
		t.Fatalf("Decode(nil) should return nil, got %v", err)
	}
}
