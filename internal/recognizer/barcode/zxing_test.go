package barcode

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/oned"
)

func renderBarcodeOnCanvas(t *testing.T, payload string, canvasW, canvasH, offsetX, offsetY int) image.Image {
	t.Helper()
	enc := oned.NewCode128Writer()
	bm, err := enc.Encode(payload, gozxing.BarcodeFormat_CODE_128, 280, 70, nil)
	if err != nil {
		t.Fatalf("encode CODE_128: %v", err)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(canvas, image.Rect(offsetX, offsetY, offsetX+bm.GetWidth(), offsetY+bm.GetHeight()), bm, image.Point{}, draw.Src)
	return canvas
}

func TestBarcodeDecodeFullCropAndFallback(t *testing.T) {
	const want = "FFCS-2026-001"
	img := renderBarcodeOnCanvas(t, want, 640, 240, 200, 60)

	rec := NewRecognizer([]string{"CODE_128", "EAN_13", "INVALID_FMT"}, true, nil)

	got, err := rec.Decode(img)
	if err != nil {
		t.Fatalf("Decode error: %v", err)
	}
	if got != want {
		t.Fatalf("Decode full image: got %q, want %q", got, want)
	}

	// Valid crop covering the barcode.
	got, err = rec.DecodeRegion(img, 180, 40, 320, 110)
	if err != nil {
		t.Fatalf("DecodeRegion error: %v", err)
	}
	if got != want {
		t.Fatalf("DecodeRegion valid crop: got %q, want %q", got, want)
	}

	// Zero-dimension crop falls back to full image.
	got, err = rec.DecodeRegion(img, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("DecodeRegion fallback error: %v", err)
	}
	if got != want {
		t.Fatalf("DecodeRegion fallback: got %q, want %q", got, want)
	}

	// Crop outside barcode area should miss.
	got, err = rec.DecodeRegion(img, 0, 0, 100, 50)
	if err != nil {
		t.Fatalf("DecodeRegion empty crop error: %v", err)
	}
	if got != "" {
		t.Fatalf("expected empty result outside barcode crop, got %q", got)
	}
}
