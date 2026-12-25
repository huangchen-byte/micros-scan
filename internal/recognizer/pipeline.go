package recognizer

import (
	"errors"
	"image"
	"log/slog"
	"sync"
	"time"

	"micros-scan/internal/config"
)

// Pipeline orchestrates QR code recognition first, with 1D barcode fallback.
type Pipeline struct {
	mu      sync.RWMutex
	qr      QRDecoder
	barcode BarcodeDecoder
	cfg     *config.Config
	logger  *slog.Logger
}

// NewPipeline creates a recognition pipeline using the given QR and Barcode decoders.
func NewPipeline(qr QRDecoder, barcode BarcodeDecoder, cfg *config.Config, logger *slog.Logger) *Pipeline {
	if logger == nil {
		logger = slog.Default()
	}
	return &Pipeline{
		qr:      qr,
		barcode: barcode,
		cfg:     cfg.Clone(),
		logger:  logger,
	}
}

// UpdateConfig replaces the active configuration and barcode decoder safely.
func (p *Pipeline) UpdateConfig(cfg *config.Config, barcode BarcodeDecoder) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg = cfg.Clone()
	if barcode != nil {
		p.barcode = barcode
	}
}

// HasQR reports whether a QR decoder is configured on the pipeline.
func (p *Pipeline) HasQR() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.qr != nil
}

// QRAvailable reports whether the QR decoder is configured and ready.
func (p *Pipeline) QRAvailable() bool {
	p.mu.RLock()
	qr := p.qr
	p.mu.RUnlock()
	return qr != nil && qr.Available()
}

// QRStatusMessage returns the QR decoder status message, or empty when absent.
func (p *Pipeline) QRStatusMessage() string {
	p.mu.RLock()
	qr := p.qr
	p.mu.RUnlock()
	if qr == nil {
		return ""
	}
	return qr.StatusMessage()
}

// HasBarcode reports whether a barcode decoder is configured on the pipeline.
func (p *Pipeline) HasBarcode() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.barcode != nil
}

func (p *Pipeline) readyQR() (QRDecoder, error) {
	p.mu.RLock()
	qr := p.qr
	p.mu.RUnlock()
	if qr == nil {
		return nil, errors.New("二维码引擎未就绪")
	}
	if !qr.Available() {
		msg := qr.StatusMessage()
		if msg == "" {
			msg = "识别引擎未就绪"
		}
		return nil, errors.New(msg)
	}
	return qr, nil
}

// DecodeQR decodes the first QR code text in the full image.
func (p *Pipeline) DecodeQR(img image.Image) (string, error) {
	if img == nil {
		return "", nil
	}
	qr, err := p.readyQR()
	if err != nil {
		return "", err
	}
	all, err := qr.Detect(img)
	if err != nil || len(all) == 0 {
		return "", err
	}
	return all[0].Text, nil
}

// DecodeQRRegion crops (x, y, width, height) and decodes the first QR code text.
func (p *Pipeline) DecodeQRRegion(img image.Image, x, y, width, height int) (string, error) {
	if img == nil {
		return "", nil
	}
	qr, err := p.readyQR()
	if err != nil {
		return "", err
	}
	sub, _, _, ok := CropImage(img, x, y, width, height)
	if !ok {
		return "", nil
	}
	all, err := qr.Detect(sub)
	if err != nil || len(all) == 0 {
		return "", err
	}
	return all[0].Text, nil
}

// DecodeAllQR decodes all QR code texts in the full image (may contain duplicates).
func (p *Pipeline) DecodeAllQR(img image.Image) ([]string, error) {
	if img == nil {
		return nil, nil
	}
	qr, err := p.readyQR()
	if err != nil {
		return nil, err
	}
	all, err := qr.Detect(img)
	if err != nil {
		return nil, err
	}
	texts := make([]string, 0, len(all))
	for _, item := range all {
		texts = append(texts, item.Text)
	}
	return texts, nil
}

// DecodeQRWithPoints decodes the first QR code with its corner coordinates.
func (p *Pipeline) DecodeQRWithPoints(img image.Image) (*QRResult, error) {
	if img == nil {
		return nil, nil
	}
	qr, err := p.readyQR()
	if err != nil {
		return nil, err
	}
	all, err := qr.Detect(img)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	res := all[0]
	return &res, nil
}

// DecodeAllQRWithPoints decodes all QR codes with their corner coordinates.
func (p *Pipeline) DecodeAllQRWithPoints(img image.Image) ([]QRResult, error) {
	if img == nil {
		return nil, nil
	}
	qr, err := p.readyQR()
	if err != nil {
		return nil, err
	}
	return qr.Detect(img)
}

// DecodeQRRegionWithPoints crops (x, y, width, height), decodes all QR codes,
// and translates corner coordinates back to the original image coordinate system.
func (p *Pipeline) DecodeQRRegionWithPoints(img image.Image, x, y, width, height int) ([]QRResult, error) {
	if img == nil {
		return nil, nil
	}
	qr, err := p.readyQR()
	if err != nil {
		return nil, err
	}
	sub, ox, oy, ok := CropImage(img, x, y, width, height)
	if !ok {
		return nil, nil
	}
	all, err := qr.Detect(sub)
	if err != nil {
		return nil, err
	}
	OffsetPoints(all, ox, oy)
	return all, nil
}

// DecodeQRDeduplicated decodes all QR codes in img and returns the raw count and deduplicated results.
func (p *Pipeline) DecodeQRDeduplicated(img image.Image) (rawCount int, dedup []QRResult, err error) {
	if img == nil {
		return 0, nil, nil
	}
	qr, err := p.readyQR()
	if err != nil {
		return 0, nil, err
	}
	raw, err := qr.Detect(img)
	if err != nil {
		return 0, nil, err
	}
	return len(raw), Deduplicate(raw), nil
}

// DecodeBarcodeRegion decodes a 1D barcode from the specified crop region.
func (p *Pipeline) DecodeBarcodeRegion(img image.Image, x, y, width, height int) (string, error) {
	if img == nil {
		return "", nil
	}
	p.mu.RLock()
	bar := p.barcode
	p.mu.RUnlock()
	if bar == nil {
		return "", errors.New("条码引擎未初始化")
	}
	return bar.DecodeRegion(img, x, y, width, height)
}

// Recognize tries QR decoding on the full image first; if nothing is found, it
// falls back to barcode decoding in the configured region and appends "_B".
func (p *Pipeline) Recognize(img image.Image, log *slog.Logger) (*RecognizeResult, error) {
	if img == nil {
		return nil, nil
	}
	if log == nil {
		log = p.logger
	}

	p.mu.RLock()
	cfg := p.cfg
	qr := p.qr
	barcode := p.barcode
	p.mu.RUnlock()

	if cfg.QRCode.Enabled && qr != nil && qr.Available() {
		start := time.Now()
		all, err := qr.Detect(img)
		if err != nil {
			log.Warn("QR code decode failed, continuing to fallback", slog.Any("error", err))
		} else if len(all) > 0 && all[0].Text != "" {
			text := all[0].Text
			elapsed := time.Since(start)
			log.Info("二维码识别成功", slog.String("code", text), slog.Int64("elapsed_ms", elapsed.Milliseconds()))
			return &RecognizeResult{
				Code:    text,
				RawCode: text,
				Source:  "qrcode",
				Elapsed: elapsed,
			}, nil
		}
	}

	if cfg.Barcode.Enabled && barcode != nil {
		log.Info("二维码未识别到内容，尝试条码识别")
		start := time.Now()
		barText, err := barcode.DecodeRegion(img, cfg.Barcode.X, cfg.Barcode.Y, cfg.Barcode.Width, cfg.Barcode.Height)
		if err != nil {
			log.Warn("条码识别异常", slog.Any("error", err))
		} else if barText != "" {
			elapsed := time.Since(start)
			log.Info("条码识别成功", slog.String("code", barText), slog.Int64("elapsed_ms", elapsed.Milliseconds()))
			return &RecognizeResult{
				Code:    barText + "_B",
				RawCode: barText,
				Source:  "barcode",
				Elapsed: elapsed,
			}, nil
		}
	}

	return nil, nil
}
