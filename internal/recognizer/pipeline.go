package recognizer

import (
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

// QR returns the underlying QRDecoder.
func (p *Pipeline) QR() QRDecoder {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.qr
}

// Barcode returns the underlying BarcodeDecoder.
func (p *Pipeline) Barcode() BarcodeDecoder {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.barcode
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
		text, err := qr.Decode(img)
		if err != nil {
			log.Warn("QR code decode failed, continuing to fallback", slog.Any("error", err))
		} else if text != "" {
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
