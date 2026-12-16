package wechat

import (
	"errors"
	"fmt"
	"image"
	"log/slog"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"micros-scan/internal/recognizer"
)

// Options configures WeChatQRCode recognizer initialization.
type Options struct {
	Enabled       bool
	ModelDir      string
	BridgeLibPath string
	NativeCache   string
	PoolSize      int
	Logger        *slog.Logger
}

// Recognizer wraps a pool of OpenCV WeChatQRCode detector instances via purego.
// If the native bridge library is unavailable, Recognizer stays in a safe
// degraded state (Available() == false) and reports an actionable StatusMessage().
type Recognizer struct {
	mu      sync.Mutex
	api     *bridgeAPI
	pool    chan uintptr
	handles []uintptr
	closed  bool

	available bool
	statusMsg string
	libPath   string
	modelDir  string
	logger    *slog.Logger
}

// NewRecognizer loads the Caffe models and native bridge library, initializing
// a thread-safe pool of WeChatQRCode detectors.
func NewRecognizer(opts Options) *Recognizer {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	rec := &Recognizer{
		modelDir: opts.ModelDir,
		logger:   opts.Logger,
	}
	if !opts.Enabled {
		rec.statusMsg = "二维码识别已在配置中禁用"
		return rec
	}

	modelPaths, err := EnsureModels(opts.ModelDir)
	if err != nil {
		rec.statusMsg = fmt.Sprintf("初始化二维码模型失败: %v", err)
		opts.Logger.Error("初始化 WeChatQRCode 模型失败", slog.Any("error", err))
		return rec
	}

	api, err := loadBridge(opts.BridgeLibPath, opts.NativeCache)
	if err != nil {
		rec.statusMsg = err.Error()
		opts.Logger.Warn("WeChatQRCode 原生桥接库未就绪，进入降级模式", slog.String("reason", err.Error()))
		return rec
	}

	poolSize := opts.PoolSize
	if poolSize <= 0 {
		poolSize = 1
	}

	pool := make(chan uintptr, poolSize)
	handles := make([]uintptr, 0, poolSize)
	errBuf := make([]byte, 1024)

	createOne := func(paths [4]string) (uintptr, string) {
		for idx := range errBuf {
			errBuf[idx] = 0
		}
		h := api.create(
			paths[0],
			paths[1],
			paths[2],
			paths[3],
			&errBuf[0],
			int32(len(errBuf)),
		)
		if h != 0 {
			return h, ""
		}
		msg := cErrToGo(errBuf)
		if msg == "" {
			msg = "wqr_create 返回空句柄"
		}
		return 0, msg
	}

	activePaths := resolveShortASCIIModelPaths(modelPaths)
	stagedFallbackTried := false

	for i := 0; i < poolSize; i++ {
		h, msg := createOne(activePaths)
		if h == 0 && i == 0 && !stagedFallbackTried && needsASCIIModelPathFallback(activePaths) {
			stagedFallbackTried = true
			if stagedPaths, ok, stageErr := stageASCIIFallbackModelPaths(modelPaths); stageErr != nil {
				opts.Logger.Warn("准备纯 ASCII 模型回退目录失败", slog.Any("error", stageErr))
			} else if ok {
				if hRetry, msgRetry := createOne(stagedPaths); hRetry != 0 {
					h = hRetry
					activePaths = stagedPaths
					opts.Logger.Info("已启用纯 ASCII 模型回退路径加载 WeChatQRCode", slog.String("dir", filepath.Dir(stagedPaths[0])))
				} else {
					msg = msgRetry
				}
			}
		}
		if h == 0 {
			for _, created := range handles {
				api.destroy(created)
			}
			api.close()
			rec.statusMsg = fmt.Sprintf("创建 WeChatQRCode 实例失败: %s", msg)
			opts.Logger.Error("创建 WeChatQRCode 检测器失败", slog.String("error", msg))
			return rec
		}
		handles = append(handles, h)
		pool <- h
	}

	rec.api = api
	rec.pool = pool
	rec.handles = handles
	rec.available = true
	rec.libPath = api.libPath
	rec.statusMsg = fmt.Sprintf("WeChatQRCode 已就绪 (实例池 %d, %s)", poolSize, api.libPath)
	opts.Logger.Info("WeChatQRCode 检测器初始化完成", slog.Int("pool_size", poolSize), slog.String("lib", api.libPath))
	return rec
}

// Available reports whether the native WeChatQRCode engine is ready.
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
		return "WeChatQRCode 未初始化"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.statusMsg
}

// Close destroys all native detector instances and unloads the bridge library.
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
	api := r.api
	handles := r.handles
	r.handles = nil
	r.api = nil
	r.mu.Unlock()

	if api != nil {
		for _, h := range handles {
			api.destroy(h)
		}
		api.close()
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

	var outList wqrResultList
	errBuf := make([]byte, 1024)
	rc := r.api.detectAndDecode(
		handle,
		&data[0],
		int32(w),
		int32(h),
		int32(stride),
		int32(ch),
		&outList,
		&errBuf[0],
		int32(len(errBuf)),
	)
	runtime.KeepAlive(data)

	if rc != 0 {
		r.api.freeResult(&outList)
		msg := cErrToGo(errBuf)
		if msg == "" {
			msg = fmt.Sprintf("native error code %d", rc)
		}
		return nil, errors.New(msg)
	}
	defer r.api.freeResult(&outList)

	if outList.count <= 0 || outList.items == 0 {
		return nil, nil
	}

	items := unsafe.Slice((*wqrItem)(ptrToUnsafe(outList.items)), int(outList.count))
	results := make([]recognizer.QRResult, 0, len(items))
	for _, it := range items {
		text := cStringToGo(it.text)
		if text == "" {
			continue
		}
		var pts [][2]float32
		if it.hasPoints != 0 {
			pts = [][2]float32{
				{it.points[0], it.points[1]},
				{it.points[2], it.points[3]},
				{it.points[4], it.points[5]},
				{it.points[6], it.points[7]},
			}
		}
		results = append(results, recognizer.QRResult{
			Text:   text,
			Points: pts,
		})
	}
	return results, nil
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
