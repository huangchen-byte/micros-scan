package barcode

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"log/slog"
	"sync"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/oned"
)

type captureHandler struct {
	mu   sync.Mutex
	msgs []string
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	h.msgs = append(h.msgs, r.Message)
	h.mu.Unlock()
	return nil
}
func (h *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureHandler) WithGroup(string) slog.Handler      { return h }
func (h *captureHandler) contains(want string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.msgs {
		if m == want {
			return true
		}
	}
	return false
}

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

func renderCompactLowContrastBarcode(t *testing.T, payload string) *image.Gray {
	t.Helper()
	enc := oned.NewCode128Writer()
	bm, err := enc.Encode(payload, gozxing.BarcodeFormat_CODE_128, 1, 1, nil)
	if err != nil {
		t.Fatalf("encode compact CODE_128: %v", err)
	}
	// Low-contrast barcode symmetric around threshold 160 (bars Y=152 -> bucket 19,
	// background Y=168 -> bucket 21). GlobalHistogramBinarizer rejects peak spread
	// <= 2 buckets on direct decodeOnce and pass {3, 0}, while pass {4, 160}
	// (upscaleBilinear + binarize at 160) restores exact 0/255 bar widths cleanly.
	padX, padY := 20, 12
	barH := 36
	w := bm.GetWidth() + padX*2
	h := barH + padY*2

	gray := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(gray, gray.Bounds(), &image.Uniform{C: color.Gray{Y: 168}}, image.Point{}, draw.Src)
	for y := padY; y < padY+barH; y++ {
		for x := 0; x < bm.GetWidth(); x++ {
			if bm.Get(x, 0) {
				gray.SetGray(padX+x, y, color.Gray{Y: 152})
			}
		}
	}
	return gray
}

func TestBarcodeDecodeFallsBackToUpscaleAndBinarize(t *testing.T) {
	const want = "MICRO-2026-99"
	img := renderCompactLowContrastBarcode(t, want)

	handler := &captureHandler{}
	rec := NewRecognizer([]string{"CODE_128"}, true, slog.New(handler))

	direct, err := rec.decodeOnce(img)
	if err != nil {
		t.Fatalf("decodeOnce error: %v", err)
	}
	if direct != "" {
		t.Fatalf("expected direct decodeOnce to miss on compact low-contrast barcode, got %q", direct)
	}

	got, err := rec.Decode(img)
	if err != nil {
		t.Fatalf("Decode fallback error: %v", err)
	}
	if got != want {
		t.Fatalf("Decode fallback: got %q, want %q", got, want)
	}
	if !handler.contains("条码经放大预处理后识别成功") {
		t.Fatal("expected debug log confirming upscale preprocessing fallback succeeded")
	}
}

func TestBarcodeDecodeRespectsMaxScaledPixelsGuard(t *testing.T) {
	// 800x600 scaled by the smallest factor (2x) yields 1600x1200 = 1,920,000 > maxScaledPixels.
	blank := image.NewGray(image.Rect(0, 0, 800, 600))
	draw.Draw(blank, blank.Bounds(), &image.Uniform{C: color.Gray{Y: 255}}, image.Point{}, draw.Src)

	rec := NewRecognizer([]string{"CODE_128"}, true, nil)
	got, err := rec.Decode(blank)
	if err != nil {
		t.Fatalf("Decode blank oversized image error: %v", err)
	}
	if got != "" {
		t.Fatalf("expected empty result on blank image, got %q", got)
	}
}

func TestPreprocessHelpersGrayUpscaleBinarize(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 20, 12))
	src.SetRGBA(10, 5, color.RGBA{R: 0, G: 0, B: 0, A: 255})
	src.SetRGBA(11, 5, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	src.SetRGBA(10, 6, color.RGBA{R: 128, G: 128, B: 128, A: 255})
	src.SetRGBA(11, 6, color.RGBA{R: 129, G: 129, B: 129, A: 255})
	sub := src.SubImage(image.Rect(10, 5, 12, 7))

	gray := toGray(sub)
	if gray.Bounds() != image.Rect(0, 0, 2, 2) {
		t.Fatalf("expected normalized gray bounds (0,0)-(2,2), got %v", gray.Bounds())
	}
	if gray.GrayAt(0, 0).Y != 0 || gray.GrayAt(1, 0).Y != 255 {
		t.Fatalf("unexpected gray conversion: (%d, %d)", gray.GrayAt(0, 0).Y, gray.GrayAt(1, 0).Y)
	}

	if same := upscaleBilinear(gray, 1); same != gray {
		t.Fatal("expected upscaleBilinear(k=1) to return input image unchanged")
	}

	up := upscaleBilinear(gray, 2)
	if up.Bounds() != image.Rect(0, 0, 4, 4) {
		t.Fatalf("expected upscaled bounds (0,0)-(4,4), got %v", up.Bounds())
	}
	if !(up.GrayAt(0, 0).Y <= up.GrayAt(1, 0).Y && up.GrayAt(1, 0).Y <= up.GrayAt(2, 0).Y && up.GrayAt(2, 0).Y <= up.GrayAt(3, 0).Y) {
		t.Fatalf("expected monotonic top-row interpolation, got [%d, %d, %d, %d]",
			up.GrayAt(0, 0).Y, up.GrayAt(1, 0).Y, up.GrayAt(2, 0).Y, up.GrayAt(3, 0).Y)
	}

	binarize(gray, 128)
	if gray.GrayAt(0, 0).Y != 0 || gray.GrayAt(1, 0).Y != 255 || gray.GrayAt(0, 1).Y != 0 || gray.GrayAt(1, 1).Y != 255 {
		t.Fatalf("unexpected binarize output at threshold 128: [%d %d; %d %d]",
			gray.GrayAt(0, 0).Y, gray.GrayAt(1, 0).Y, gray.GrayAt(0, 1).Y, gray.GrayAt(1, 1).Y)
	}
}
