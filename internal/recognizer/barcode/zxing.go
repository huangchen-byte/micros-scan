package barcode

import (
	"fmt"
	"image"
	"log/slog"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/oned"

	"micros-scan/internal/recognizer"
)

// Recognizer decodes 1D barcodes using pure-Go gozxing, matching BarCodeRecognizer.java.
type Recognizer struct {
	formats   []gozxing.BarcodeFormat
	readers   []gozxing.Reader
	hints     map[gozxing.DecodeHintType]any
	tryHarder bool
	logger    *slog.Logger
}

// NewRecognizer initializes a ZXing 1D barcode recognizer for the configured formats.
func NewRecognizer(formatNames []string, tryHarder bool, logger *slog.Logger) *Recognizer {
	if logger == nil {
		logger = slog.Default()
	}
	r := &Recognizer{
		tryHarder: tryHarder,
		logger:    logger,
	}

	for _, raw := range formatNames {
		name := strings.ToUpper(strings.TrimSpace(raw))
		f, reader, ok := buildReaderForFormat(name)
		if !ok {
			logger.Warn("无效的条码格式，已跳过", slog.String("format", raw))
			continue
		}
		r.formats = append(r.formats, f)
		r.readers = append(r.readers, reader)
	}

	// Default fallback if config had empty or all-invalid formats.
	if len(r.readers) == 0 {
		for _, name := range []string{"CODE_128", "CODE_39", "CODE_93", "ITF", "EAN_13", "EAN_8", "UPC_A", "UPC_E"} {
			f, reader, ok := buildReaderForFormat(name)
			if ok {
				r.formats = append(r.formats, f)
				r.readers = append(r.readers, reader)
			}
		}
	}

	r.hints = map[gozxing.DecodeHintType]any{
		gozxing.DecodeHintType_POSSIBLE_FORMATS: r.formats,
		gozxing.DecodeHintType_TRY_HARDER:       tryHarder,
	}
	return r
}

func buildReaderForFormat(name string) (gozxing.BarcodeFormat, gozxing.Reader, bool) {
	switch name {
	case "CODE_128":
		return gozxing.BarcodeFormat_CODE_128, oned.NewCode128Reader(), true
	case "CODE_39":
		return gozxing.BarcodeFormat_CODE_39, oned.NewCode39Reader(), true
	case "CODE_93":
		return gozxing.BarcodeFormat_CODE_93, oned.NewCode93Reader(), true
	case "ITF":
		return gozxing.BarcodeFormat_ITF, oned.NewITFReader(), true
	case "EAN_13":
		return gozxing.BarcodeFormat_EAN_13, oned.NewEAN13Reader(), true
	case "EAN_8":
		return gozxing.BarcodeFormat_EAN_8, oned.NewEAN8Reader(), true
	case "UPC_A":
		return gozxing.BarcodeFormat_UPC_A, oned.NewUPCAReader(), true
	case "UPC_E":
		return gozxing.BarcodeFormat_UPC_E, oned.NewUPCEReader(), true
	case "CODABAR":
		return gozxing.BarcodeFormat_CODABAR, oned.NewCodaBarReader(), true
	default:
		return 0, nil, false
	}
}

// Decode attempts to decode a 1D barcode from the entire image.
func (r *Recognizer) Decode(img image.Image) (string, error) {
	if img == nil {
		return "", nil
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", fmt.Errorf("create binary bitmap: %w", err)
	}
	for _, reader := range r.readers {
		res, err := reader.Decode(bmp, r.hints)
		if err == nil && res != nil && res.GetText() != "" {
			return res.GetText(), nil
		}
	}
	return "", nil
}

// DecodeRegion crops img to (x, y, width, height) and decodes a barcode.
// Matching BarCodeRecognizer.java:92-96, if the crop region is invalid (e.g. width <= 0 or height <= 0),
// it automatically falls back to scanning the full image.
func (r *Recognizer) DecodeRegion(img image.Image, x, y, width, height int) (string, error) {
	if img == nil {
		return "", nil
	}
	target := img
	if sub, _, _, ok := recognizer.CropImage(img, x, y, width, height); ok {
		target = sub
	}
	return r.Decode(target)
}
