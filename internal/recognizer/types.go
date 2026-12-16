package recognizer

import (
	"image"
	"time"
)

// QRResult holds the decoded text and optional 4 corner coordinates of a QR code.
// Points are ordered clockwise starting from top-left: [4][2]float32 -> [x, y].
type QRResult struct {
	Text   string       `json:"text"`
	Points [][2]float32 `json:"points"`
}

// QRDecoder defines the QR code recognition contract matching QrCodeRecognizer.
type QRDecoder interface {
	Decode(img image.Image) (string, error)
	DecodeFromImage(img image.Image, x, y, width, height int) (string, error)
	DecodeAll(img image.Image) ([]string, error)
	DecodeWithPoints(img image.Image) (*QRResult, error)
	DecodeFromImageWithPoint(img image.Image, x, y, width, height int) (*QRResult, error)
	DecodeFromImageWithPoints(img image.Image, x, y, width, height int) ([]QRResult, error)
	DecodeAllWithPoints(img image.Image) ([]QRResult, error)
	Available() bool
	StatusMessage() string
	Close() error
}

// BarcodeDecoder defines the 1D barcode recognition contract matching BarCodeRecognizer.
type BarcodeDecoder interface {
	Decode(img image.Image) (string, error)
	DecodeRegion(img image.Image, x, y, width, height int) (string, error)
}

// RecognizeResult describes the outcome of running the QR -> Barcode pipeline.
type RecognizeResult struct {
	Code    string
	RawCode string
	Source  string // "qrcode" or "barcode"
	Elapsed time.Duration
}

// Deduplicate removes duplicate QRResult items by Text while preserving first-seen order.
func Deduplicate(results []QRResult) []QRResult {
	if len(results) == 0 {
		return results
	}
	seen := make(map[string]struct{}, len(results))
	out := make([]QRResult, 0, len(results))
	for _, r := range results {
		if r.Text == "" {
			continue
		}
		if _, ok := seen[r.Text]; ok {
			continue
		}
		seen[r.Text] = struct{}{}
		out = append(out, r)
	}
	return out
}
