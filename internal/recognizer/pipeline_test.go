package recognizer

import (
	"image"
	"image/color"
	"testing"

	"micros-scan/internal/config"
)

type stubQR struct {
	available bool
	text      string
	err       error
	calls     int
}

func (s *stubQR) Decode(image.Image) (string, error) {
	s.calls++
	return s.text, s.err
}
func (s *stubQR) DecodeFromImage(image.Image, int, int, int, int) (string, error) {
	return s.text, s.err
}
func (s *stubQR) DecodeAll(image.Image) ([]string, error) { return nil, nil }
func (s *stubQR) DecodeWithPoints(image.Image) (*QRResult, error) {
	return nil, nil
}
func (s *stubQR) DecodeFromImageWithPoint(image.Image, int, int, int, int) (*QRResult, error) {
	return nil, nil
}
func (s *stubQR) DecodeFromImageWithPoints(image.Image, int, int, int, int) ([]QRResult, error) {
	return nil, nil
}
func (s *stubQR) DecodeAllWithPoints(image.Image) ([]QRResult, error) { return nil, nil }
func (s *stubQR) Available() bool                                     { return s.available }
func (s *stubQR) StatusMessage() string                               { return "stub" }
func (s *stubQR) Close() error                                        { return nil }

type stubBarcode struct {
	text  string
	err   error
	calls int
	lastX int
	lastY int
	lastW int
	lastH int
}

func (s *stubBarcode) Decode(image.Image) (string, error) {
	s.calls++
	return s.text, s.err
}

func (s *stubBarcode) DecodeRegion(_ image.Image, x, y, w, h int) (string, error) {
	s.calls++
	s.lastX, s.lastY, s.lastW, s.lastH = x, y, w, h
	return s.text, s.err
}

func TestPipelineQRPriorityAndBarcodeFallback(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))

	// Case 1: QR hits -> barcode not called, no _B suffix.
	qr := &stubQR{available: true, text: "QR-123"}
	bar := &stubBarcode{text: "BAR-999"}
	p := NewPipeline(qr, bar, config.Default(), nil)

	res, err := p.Recognize(img, nil)
	if err != nil {
		t.Fatalf("Recognize failed: %v", err)
	}
	if res == nil || res.Code != "QR-123" || res.Source != "qrcode" {
		t.Fatalf("unexpected QR result: %+v", res)
	}
	if bar.calls != 0 {
		t.Fatalf("expected barcode not called when QR succeeds, got %d", bar.calls)
	}

	// Case 2: QR misses -> barcode called with configured crop, _B suffix added.
	qr.text = ""
	res, err = p.Recognize(img, nil)
	if err != nil {
		t.Fatalf("Recognize failed: %v", err)
	}
	if res == nil || res.Code != "BAR-999_B" || res.RawCode != "BAR-999" || res.Source != "barcode" {
		t.Fatalf("unexpected barcode fallback result: %+v", res)
	}
	if bar.lastW != 450 || bar.lastH != 150 || bar.lastX != 540 || bar.lastY != 60 {
		t.Fatalf("unexpected crop forwarded: (%d,%d,%d,%d)", bar.lastX, bar.lastY, bar.lastW, bar.lastH)
	}
}

func TestDeduplicateAndOffsetPoints(t *testing.T) {
	in := []QRResult{
		{Text: "A", Points: [][2]float32{{1, 2}, {3, 4}, {5, 6}, {7, 8}}},
		{Text: "B", Points: [][2]float32{{10, 20}}},
		{Text: "A", Points: [][2]float32{{9, 9}}},
		{Text: ""},
	}
	OffsetPoints(in, 100, 50)
	if in[0].Points[0] != [2]float32{101, 52} {
		t.Fatalf("unexpected offset point: %v", in[0].Points[0])
	}
	dedup := Deduplicate(in)
	if len(dedup) != 2 || dedup[0].Text != "A" || dedup[1].Text != "B" {
		t.Fatalf("unexpected dedup result: %+v", dedup)
	}
}

func TestCropImageClampingAndToBGRBytes(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 20, 10))
	img.SetRGBA(15, 5, color.RGBA{R: 10, G: 20, B: 30, A: 255})

	sub, ox, oy, ok := CropImage(img, 10, 2, 50, 50)
	if !ok || ox != 10 || oy != 2 {
		t.Fatalf("unexpected crop: ok=%v ox=%d oy=%d", ok, ox, oy)
	}
	if sub.Bounds().Dx() != 10 || sub.Bounds().Dy() != 8 {
		t.Fatalf("unexpected cropped size: %v", sub.Bounds())
	}

	bgr, w, h, stride, ch := ToBGRBytes(sub)
	if w != 10 || h != 8 || stride != 30 || ch != 3 {
		t.Fatalf("unexpected BGR metadata: %dx%d stride=%d ch=%d", w, h, stride, ch)
	}
	// Pixel at (15, 5) is (5, 3) in sub.
	idx := 3*stride + 5*3
	if bgr[idx] != 30 || bgr[idx+1] != 20 || bgr[idx+2] != 10 {
		t.Fatalf("unexpected BGR values: got (%d,%d,%d)", bgr[idx], bgr[idx+1], bgr[idx+2])
	}
}
