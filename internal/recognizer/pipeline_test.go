package recognizer

import (
	"image"
	"image/color"
	"testing"

	"micros-scan/internal/config"
)

type stubQR struct {
	available  bool
	results    []QRResult
	err        error
	calls      int
	lastBounds image.Rectangle
}

func (s *stubQR) Detect(img image.Image) ([]QRResult, error) {
	s.calls++
	if img != nil {
		s.lastBounds = img.Bounds()
	}
	if s.err != nil {
		return nil, s.err
	}
	out := make([]QRResult, len(s.results))
	for i, r := range s.results {
		pts := make([][2]float32, len(r.Points))
		copy(pts, r.Points)
		out[i] = QRResult{Text: r.Text, Points: pts}
	}
	return out, nil
}

func (s *stubQR) Available() bool       { return s.available }
func (s *stubQR) StatusMessage() string { return "stub" }
func (s *stubQR) Close() error          { return nil }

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
	qr := &stubQR{available: true, results: []QRResult{{Text: "QR-123"}}}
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
	qr.results = nil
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

func TestPipelineDeepQRAndBarcodeMethods(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 150))
	qr := &stubQR{
		available: true,
		results: []QRResult{
			{Text: "A", Points: [][2]float32{{1, 2}, {3, 4}}},
			{Text: "A", Points: [][2]float32{{5, 6}, {7, 8}}},
			{Text: "B", Points: [][2]float32{{10, 20}}},
		},
	}
	bar := &stubBarcode{text: "BAR-42"}
	p := NewPipeline(qr, bar, config.Default(), nil)

	if !p.HasQR() || !p.QRAvailable() || p.QRStatusMessage() != "stub" || !p.HasBarcode() {
		t.Fatalf("unexpected capability flags: hasQR=%v avail=%v msg=%q hasBar=%v",
			p.HasQR(), p.QRAvailable(), p.QRStatusMessage(), p.HasBarcode())
	}

	// DecodeQRRegion applies real CropImage.
	text, err := p.DecodeQRRegion(img, 10, 20, 50, 40)
	if err != nil || text != "A" {
		t.Fatalf("DecodeQRRegion got (%q, %v), want (A, nil)", text, err)
	}
	if qr.lastBounds.Dx() != 50 || qr.lastBounds.Dy() != 40 {
		t.Fatalf("expected cropped bounds 50x40, got %v", qr.lastBounds)
	}

	// DecodeQRRegionWithPoints applies real CropImage and OffsetPoints.
	ptsRes, err := p.DecodeQRRegionWithPoints(img, 10, 20, 50, 40)
	if err != nil || len(ptsRes) != 3 {
		t.Fatalf("DecodeQRRegionWithPoints got (%+v, %v)", ptsRes, err)
	}
	if ptsRes[0].Points[0] != [2]float32{11, 22} || ptsRes[2].Points[0] != [2]float32{20, 40} {
		t.Fatalf("unexpected offset points: %+v", ptsRes)
	}

	// DecodeAllQR preserves raw list order and duplicates.
	allTexts, err := p.DecodeAllQR(img)
	if err != nil || len(allTexts) != 3 || allTexts[0] != "A" || allTexts[1] != "A" || allTexts[2] != "B" {
		t.Fatalf("DecodeAllQR got (%v, %v)", allTexts, err)
	}

	// DecodeQRDeduplicated returns rawCount and deduplicated slice.
	rawCount, dedup, err := p.DecodeQRDeduplicated(img)
	if err != nil || rawCount != 3 || len(dedup) != 2 || dedup[0].Text != "A" || dedup[1].Text != "B" {
		t.Fatalf("DecodeQRDeduplicated got raw=%d dedup=%+v err=%v", rawCount, dedup, err)
	}

	// DecodeBarcodeRegion forwards region to barcode decoder.
	barText, err := p.DecodeBarcodeRegion(img, 5, 6, 70, 30)
	if err != nil || barText != "BAR-42" {
		t.Fatalf("DecodeBarcodeRegion got (%q, %v)", barText, err)
	}
	if bar.lastX != 5 || bar.lastY != 6 || bar.lastW != 70 || bar.lastH != 30 {
		t.Fatalf("unexpected barcode region: (%d,%d,%d,%d)", bar.lastX, bar.lastY, bar.lastW, bar.lastH)
	}

	// Nil engines report clear errors for non-nil images and stay safe for nil images.
	empty := NewPipeline(nil, nil, config.Default(), nil)
	if got, err := empty.DecodeQR(nil); err != nil || got != "" {
		t.Fatalf("expected nil image safe, got (%q, %v)", got, err)
	}
	if _, err := empty.DecodeQR(img); err == nil {
		t.Fatal("expected error when QR engine is nil")
	}
	if _, err := empty.DecodeBarcodeRegion(img, 0, 0, 10, 10); err == nil {
		t.Fatal("expected error when barcode engine is nil")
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
