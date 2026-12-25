package httpserver

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"micros-scan/internal/config"
	"micros-scan/internal/recognizer"
)

//go:embed sample/sample_qrcode.png
var embeddedSampleQR []byte

// Server exposes optional local debugging endpoints compatible with ScanController.java.
type Server struct {
	mu       sync.Mutex
	pipeline *recognizer.Pipeline
	logger   *slog.Logger
	onChange func()

	srv      *http.Server
	listener net.Listener
	addr     string
	cfg      config.HTTPConfig
	running  bool
}

// NewServer creates a controllable HTTP debug server around qr.
func NewServer(qr recognizer.QRDecoder, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		pipeline: recognizer.NewPipeline(qr, nil, config.Default(), logger),
		logger:   logger,
	}
}

// SetOnChange registers a callback triggered when server running state changes.
func (s *Server) SetOnChange(fn func()) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *Server) notify() {
	s.mu.Lock()
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// Running reports whether the HTTP server is currently listening.
func (s *Server) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Addr returns the bound host:port and context path URL when running.
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return ""
	}
	return "http://" + s.addr + normalizeContextPath(s.cfg.ContextPath)
}

// Start binds and begins serving HTTP requests according to cfg.
func (s *Server) Start(cfg config.HTTPConfig) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	listenAddr := net.JoinHostPort(host, strconv.Itoa(cfg.Port))
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		s.mu.Unlock()
		return fmt.Errorf("监听本地 HTTP 服务失败 (%s): %w", listenAddr, err)
	}

	maxFileBytes := int64(cfg.MaxFileMB) * 1024 * 1024
	if maxFileBytes <= 0 {
		maxFileBytes = 10 << 20
	}

	mux := s.buildMux(normalizeContextPath(cfg.ContextPath), maxFileBytes)
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	s.srv = srv
	s.listener = ln
	s.addr = ln.Addr().String()
	s.cfg = cfg
	s.running = true
	s.mu.Unlock()

	s.logger.Info("本地 HTTP 调试服务已启动", slog.String("url", s.Addr()))
	s.notify()

	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logger.Error("本地 HTTP 调试服务异常退出", slog.Any("error", err))
			s.mu.Lock()
			s.running = false
			s.srv = nil
			s.listener = nil
			s.mu.Unlock()
			s.notify()
		}
	}()
	return nil
}

// Stop gracefully shuts down the HTTP server.
func (s *Server) Stop(ctx context.Context) error {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return nil
	}
	srv := s.srv
	s.running = false
	s.srv = nil
	s.listener = nil
	s.addr = ""
	s.mu.Unlock()

	var err error
	if srv != nil {
		err = srv.Shutdown(ctx)
	}
	s.logger.Info("本地 HTTP 调试服务已停止")
	s.notify()
	return err
}

func normalizeContextPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return strings.TrimRight(p, "/")
}

// Handler returns the http.Handler for testing or embedding without opening a socket.
func (s *Server) Handler(contextPath string, maxFileBytes int64) http.Handler {
	if maxFileBytes <= 0 {
		maxFileBytes = 10 << 20
	}
	return s.buildMux(normalizeContextPath(contextPath), maxFileBytes)
}

func (s *Server) buildMux(prefix string, maxFileBytes int64) *http.ServeMux {
	mux := http.NewServeMux()
	base := prefix + "/scan/qrcode"

	mux.HandleFunc("GET "+base, s.handleSample)
	mux.HandleFunc("POST "+base+"/decode", s.withUpload(maxFileBytes, s.handleDecode))
	mux.HandleFunc("POST "+base+"/decodeFromImage", s.withUpload(maxFileBytes, s.handleDecodeFromImage))
	mux.HandleFunc("POST "+base+"/decodeAll", s.withUpload(maxFileBytes, s.handleDecodeAll))
	mux.HandleFunc("POST "+base+"/decodeWithPoints", s.withUpload(maxFileBytes, s.handleDecodeWithPoints))
	mux.HandleFunc("POST "+base+"/decodeAllWithPoints", s.withUpload(maxFileBytes, s.handleDecodeAllWithPoints))
	mux.HandleFunc("POST "+base+"/decodeFromImageWithPoints", s.withUpload(maxFileBytes, s.handleDecodeFromImageWithPoints))
	mux.HandleFunc("POST "+base+"/deduplicate", s.withUpload(maxFileBytes, s.handleDeduplicate))
	return mux
}

func (s *Server) qrUnavailableMessage() string {
	msg := s.pipeline.QRStatusMessage()
	if msg == "" {
		return "二维码引擎未就绪"
	}
	return msg
}

func (s *Server) handleSample(w http.ResponseWriter, r *http.Request) {
	if !s.pipeline.QRAvailable() {
		writeJSON(w, http.StatusOK, map[string]any{
			"success": false,
			"message": s.qrUnavailableMessage(),
		})
		return
	}
	img, err := recognizer.DecodeImage(bytes.NewReader(embeddedSampleQR))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"success": false,
			"message": "测试图片读取失败: " + err.Error(),
		})
		return
	}
	start := time.Now()
	rawCount, dedup, err := s.pipeline.DecodeQRDeduplicated(img)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	if dedup == nil {
		dedup = []recognizer.QRResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"rawCount":   rawCount,
		"dedupCount": len(dedup),
		"elapsedMs":  time.Since(start).Milliseconds(),
		"results":    dedup,
	})
}

func (s *Server) withUpload(maxFileBytes int64, fn func(http.ResponseWriter, *http.Request, image.Image)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.pipeline.QRAvailable() {
			writeJSON(w, http.StatusOK, map[string]any{
				"success": false,
				"message": s.qrUnavailableMessage(),
			})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxFileBytes+(1<<20))
		if err := r.ParseMultipartForm(maxFileBytes); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"success": false,
				"message": "解析上传表单失败: " + err.Error(),
			})
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"success": false,
				"message": "缺少上传字段 file",
			})
			return
		}
		defer file.Close()

		img, err := recognizer.DecodeImage(file)
		if err != nil || img == nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"success": false,
				"message": "图片读取失败",
			})
			return
		}
		fn(w, r, img)
	}
}

func (s *Server) handleDecode(w http.ResponseWriter, _ *http.Request, img image.Image) {
	text, err := s.pipeline.DecodeQR(img)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": text != "",
		"text":    text,
	})
}

func (s *Server) handleDecodeFromImage(w http.ResponseWriter, r *http.Request, img image.Image) {
	x, y, width, height := parseCropParams(r)
	text, err := s.pipeline.DecodeQRRegion(img, x, y, width, height)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": text != "",
		"text":    text,
	})
}

func (s *Server) handleDecodeAll(w http.ResponseWriter, _ *http.Request, img image.Image) {
	results, err := s.pipeline.DecodeAllQR(img)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": err.Error()})
		return
	}
	if results == nil {
		results = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"count":   len(results),
		"results": results,
	})
}

func (s *Server) handleDecodeWithPoints(w http.ResponseWriter, _ *http.Request, img image.Image) {
	res, err := s.pipeline.DecodeQRWithPoints(img)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": err.Error()})
		return
	}
	if res == nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": "未识别到二维码"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"text":    res.Text,
		"points":  res.Points,
	})
}

func (s *Server) handleDecodeAllWithPoints(w http.ResponseWriter, _ *http.Request, img image.Image) {
	results, err := s.pipeline.DecodeAllQRWithPoints(img)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": err.Error()})
		return
	}
	if results == nil {
		results = []recognizer.QRResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"count":   len(results),
		"results": results,
	})
}

func (s *Server) handleDecodeFromImageWithPoints(w http.ResponseWriter, r *http.Request, img image.Image) {
	x, y, width, height := parseCropParams(r)
	results, err := s.pipeline.DecodeQRRegionWithPoints(img, x, y, width, height)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": err.Error()})
		return
	}
	if results == nil {
		results = []recognizer.QRResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"count":   len(results),
		"results": results,
	})
}

func (s *Server) handleDeduplicate(w http.ResponseWriter, _ *http.Request, img image.Image) {
	rawCount, dedup, err := s.pipeline.DecodeQRDeduplicated(img)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": err.Error()})
		return
	}
	if dedup == nil {
		dedup = []recognizer.QRResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"rawCount":   rawCount,
		"dedupCount": len(dedup),
		"results":    dedup,
	})
}

func parseCropParams(r *http.Request) (x, y, width, height int) {
	x = parseIntOrDefault(r.FormValue("x"), 0)
	y = parseIntOrDefault(r.FormValue("y"), 0)
	width = parseIntOrDefault(r.FormValue("width"), recognizer.DefaultDebugCrop.Dx())
	height = parseIntOrDefault(r.FormValue("height"), recognizer.DefaultDebugCrop.Dy())
	return x, y, width, height
}

func parseIntOrDefault(raw string, def int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	return v
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
