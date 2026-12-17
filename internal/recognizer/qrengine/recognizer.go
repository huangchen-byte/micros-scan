package qrengine

import (
	"errors"
	"fmt"
	"image"
	"log/slog"
	"sync"

	"micros-scan/internal/recognizer"
)

// Options configures QR recognizer initialization.
type Options struct {
	Enabled  bool
	PoolSize int
	Logger   *slog.Logger
}

// Recognizer wraps a pool of in-memory QR detector instances.
// When built without the native_engine build tag, Recognizer stays in a safe
// degraded state (Available() == false) and reports StatusMessage().
type Recognizer struct {
	mu      sync.Mutex
	pool    chan nativeHandle
	handles []nativeHandle
	closed  bool

	available bool
	statusMsg string
	logger    *slog.Logger
}

// NewRecognizer decrypts the embedded model asset in memory and initializes
// a thread-safe pool of QR detectors without writing any files to disk.
func NewRecognizer(opts Options) *Recognizer {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	rec := &Recognizer{
		logger: opts.Logger,
	}
	if !opts.Enabled {
		rec.statusMsg = "二维码识别已在配置中禁用"
		return rec
	}

	bufs, err := loadModelBuffers()
	if err != nil {
		rec.statusMsg = fmt.Sprintf("初始化识别资源失败: %v", err)
		opts.Logger.Error("初始化二维码识别资源失败", slog.Any("error", err))
		return rec
	}

	poolSize := opts.PoolSize
	if poolSize <= 0 {
		poolSize = 1
	}

	pool := make(chan nativeHandle, poolSize)
	handles := make([]nativeHandle, 0, poolSize)

	for i := 0; i < poolSize; i++ {
		h, createErr := nativeCreate(bufs)
		if createErr != nil {
			for _, created := range handles {
				nativeDestroy(created)
			}
			rec.statusMsg = fmt.Sprintf("初始化识别引擎失败: %v", createErr)
			opts.Logger.Warn("二维码识别引擎未就绪，进入降级模式", slog.Any("reason", createErr))
			return rec
		}
		handles = append(handles, h)
		pool <- h
	}

	rec.pool = pool
	rec.handles = handles
	rec.available = true
	rec.statusMsg = fmt.Sprintf("已就绪 (实例池 %d)", poolSize)
	opts.Logger.Info("二维码识别引擎初始化完成", slog.Int("pool_size", poolSize))
	return rec
}

// Available reports whether the native QR engine is ready.
func (r *Recognizer) Available() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.available && !r.closed
}

// StatusMessage returns a human-readable engine status or degradation reason.
func (r *Recognizer) StatusMessage() string {
	if r == nil {
		return "识别引擎未初始化"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.statusMsg
}

// Close destroys all native detector instances.
func (r *Recognizer) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	r.available = false
	handles := r.handles
	r.handles = nil
	r.mu.Unlock()

	for _, h := range handles {
		nativeDestroy(h)
	}
	return nil
}

func (r *Recognizer) detectAll(img image.Image) ([]recognizer.QRResult, error) {
	if img == nil {
		return nil, nil
	}
	if !r.Available() {
		return nil, errors.New(r.StatusMessage())
	}

	data, w, h, stride, ch := recognizer.ToBGRBytes(img)
	if len(data) == 0 || w <= 0 || h <= 0 {
		return nil, nil
	}

	handle := <-r.pool
	defer func() {
		r.pool <- handle
	}()

	return nativeDetectAndDecode(handle, data, w, h, stride, ch)
}

// Decode decodes the first QR code text in the full image.
func (r *Recognizer) Decode(img image.Image) (string, error) {
	all, err := r.detectAll(img)
	if err != nil || len(all) == 0 {
		return "", err
	}
	return all[0].Text, nil
}

// DecodeFromImage crops (x, y, width, height) and decodes the first QR code text.
func (r *Recognizer) DecodeFromImage(img image.Image, x, y, width, height int) (string, error) {
	sub, _, _, ok := recognizer.CropImage(img, x, y, width, height)
	if !ok {
		return "", nil
	}
	return r.Decode(sub)
}

// DecodeAll decodes all QR code texts in the full image (may contain duplicates).
func (r *Recognizer) DecodeAll(img image.Image) ([]string, error) {
	all, err := r.detectAll(img)
	if err != nil {
		return nil, err
	}
	texts := make([]string, 0, len(all))
	for _, item := range all {
		texts = append(texts, item.Text)
	}
	return texts, nil
}

// DecodeWithPoints decodes the first QR code with its 4 corner coordinates.
func (r *Recognizer) DecodeWithPoints(img image.Image) (*recognizer.QRResult, error) {
	all, err := r.detectAll(img)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	res := all[0]
	return &res, nil
}

// DecodeFromImageWithPoint crops (x, y, width, height), decodes the first QR code,
// and translates its corner coordinates back to the original image coordinate system.
func (r *Recognizer) DecodeFromImageWithPoint(img image.Image, x, y, width, height int) (*recognizer.QRResult, error) {
	sub, ox, oy, ok := recognizer.CropImage(img, x, y, width, height)
	if !ok {
		return nil, nil
	}
	all, err := r.detectAll(sub)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	recognizer.OffsetPoints(all[:1], ox, oy)
	res := all[0]
	return &res, nil
}

// DecodeAllWithPoints decodes all QR codes with their 4 corner coordinates.
func (r *Recognizer) DecodeAllWithPoints(img image.Image) ([]recognizer.QRResult, error) {
	return r.detectAll(img)
}

// DecodeFromImageWithPoints crops (x, y, width, height), decodes all QR codes,
// and translates their corner coordinates back to the original image coordinate system.
func (r *Recognizer) DecodeFromImageWithPoints(img image.Image, x, y, width, height int) ([]recognizer.QRResult, error) {
	sub, ox, oy, ok := recognizer.CropImage(img, x, y, width, height)
	if !ok {
		return nil, nil
	}
	all, err := r.detectAll(sub)
	if err != nil {
		return nil, err
	}
	recognizer.OffsetPoints(all, ox, oy)
	return all, nil
}
