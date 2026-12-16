package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"micros-scan/internal/config"
	"micros-scan/internal/recognizer"
)

type mockQRDecoder struct {
	available bool
	lastCrop  [4]int
}

func (m *mockQRDecoder) Decode(image.Image) (string, error) { return "QR-SINGLE", nil }
func (m *mockQRDecoder) DecodeFromImage(_ image.Image, x, y, w, h int) (string, error) {
	m.lastCrop = [4]int{x, y, w, h}
	return "QR-CROP", nil
}
func (m *mockQRDecoder) DecodeAll(image.Image) ([]string, error) {
	return []string{"QR-1", "QR-1", "QR-2"}, nil
}
func (m *mockQRDecoder) DecodeWithPoints(image.Image) (*recognizer.QRResult, error) {
	return &recognizer.QRResult{
		Text:   "QR-PT",
		Points: [][2]float32{{1, 2}, {3, 2}, {3, 4}, {1, 4}},
	}, nil
}
func (m *mockQRDecoder) DecodeFromImageWithPoint(_ image.Image, x, y, w, h int) (*recognizer.QRResult, error) {
	m.lastCrop = [4]int{x, y, w, h}
	return &recognizer.QRResult{Text: "QR-CROP-PT"}, nil
}
func (m *mockQRDecoder) DecodeFromImageWithPoints(_ image.Image, x, y, w, h int) ([]recognizer.QRResult, error) {
	m.lastCrop = [4]int{x, y, w, h}
	return []recognizer.QRResult{{Text: "QR-CROP-1"}}, nil
}
func (m *mockQRDecoder) DecodeAllWithPoints(image.Image) ([]recognizer.QRResult, error) {
	return []recognizer.QRResult{
		{Text: "DUP-1", Points: [][2]float32{{0, 0}, {10, 0}, {10, 10}, {0, 10}}},
		{Text: "DUP-1", Points: [][2]float32{{0, 0}, {10, 0}, {10, 10}, {0, 10}}},
		{Text: "UNIQ-2", Points: [][2]float32{{20, 20}, {30, 20}, {30, 30}, {20, 30}}},
	}, nil
}
func (m *mockQRDecoder) Available() bool       { return m.available }
func (m *mockQRDecoder) StatusMessage() string { return "unavailable in test" }
func (m *mockQRDecoder) Close() error          { return nil }

func makeMultipartPNG(t *testing.T) (*bytes.Buffer, string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.SetRGBA(0, 0, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "test.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(pngBuf.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, mw.FormDataContentType()
}

func TestAllEightScanControllerEndpoints(t *testing.T) {
	mock := &mockQRDecoder{available: true}
	srv := NewServer(mock, nil)
	h := srv.Handler("/scan-config", 10<<20)

	// 1. GET /scan-config/scan/qrcode
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/scan-config/scan/qrcode", nil))
	var sampleResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &sampleResp); err != nil {
		t.Fatal(err)
	}
	if sampleResp["success"] != true || sampleResp["rawCount"] != float64(3) || sampleResp["dedupCount"] != float64(2) {
		t.Fatalf("unexpected sample response: %+v", sampleResp)
	}

	// 2. POST /decode
	body, ct := makeMultipartPNG(t)
	req := httptest.NewRequest(http.MethodPost, "/scan-config/scan/qrcode/decode", body)
	req.Header.Set("Content-Type", ct)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var decodeResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &decodeResp)
	if decodeResp["success"] != true || decodeResp["text"] != "QR-SINGLE" {
		t.Fatalf("unexpected /decode response: %+v", decodeResp)
	}

	// 3. POST /decodeFromImage (defaults 0,0,600,650 + custom override)
	body, ct = makeMultipartPNG(t)
	req = httptest.NewRequest(http.MethodPost, "/scan-config/scan/qrcode/decodeFromImage?x=12&y=34&width=100&height=200", body)
	req.Header.Set("Content-Type", ct)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if mock.lastCrop != [4]int{12, 34, 100, 200} {
		t.Fatalf("unexpected crop params: %+v", mock.lastCrop)
	}

	// 4. POST /decodeAll
	body, ct = makeMultipartPNG(t)
	req = httptest.NewRequest(http.MethodPost, "/scan-config/scan/qrcode/decodeAll", body)
	req.Header.Set("Content-Type", ct)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var allResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &allResp)
	if allResp["count"] != float64(3) {
		t.Fatalf("unexpected /decodeAll response: %+v", allResp)
	}

	// 5. POST /decodeWithPoints
	body, ct = makeMultipartPNG(t)
	req = httptest.NewRequest(http.MethodPost, "/scan-config/scan/qrcode/decodeWithPoints", body)
	req.Header.Set("Content-Type", ct)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var ptResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &ptResp)
	if ptResp["success"] != true || ptResp["text"] != "QR-PT" {
		t.Fatalf("unexpected /decodeWithPoints response: %+v", ptResp)
	}

	// 6. POST /decodeAllWithPoints
	body, ct = makeMultipartPNG(t)
	req = httptest.NewRequest(http.MethodPost, "/scan-config/scan/qrcode/decodeAllWithPoints", body)
	req.Header.Set("Content-Type", ct)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var allPtResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &allPtResp)
	if allPtResp["count"] != float64(3) {
		t.Fatalf("unexpected /decodeAllWithPoints response: %+v", allPtResp)
	}

	// 7. POST /decodeFromImageWithPoints (default dimensions)
	body, ct = makeMultipartPNG(t)
	req = httptest.NewRequest(http.MethodPost, "/scan-config/scan/qrcode/decodeFromImageWithPoints", body)
	req.Header.Set("Content-Type", ct)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if mock.lastCrop != [4]int{0, 0, 600, 650} {
		t.Fatalf("expected default crop (0,0,600,650), got %+v", mock.lastCrop)
	}

	// 8. POST /deduplicate
	body, ct = makeMultipartPNG(t)
	req = httptest.NewRequest(http.MethodPost, "/scan-config/scan/qrcode/deduplicate", body)
	req.Header.Set("Content-Type", ct)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var dedupResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &dedupResp)
	if dedupResp["rawCount"] != float64(3) || dedupResp["dedupCount"] != float64(2) {
		t.Fatalf("unexpected /deduplicate response: %+v", dedupResp)
	}
}

func TestServerStartAndStopLifecycle(t *testing.T) {
	srv := NewServer(&mockQRDecoder{available: true}, nil)
	cfg := config.Default().HTTP
	cfg.Host = "127.0.0.1"
	cfg.Port = 0

	if err := srv.Start(cfg); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if !srv.Running() || srv.Addr() == "" {
		t.Fatalf("expected running server, addr=%q", srv.Addr())
	}

	resp, err := http.Get(srv.Addr() + "/scan/qrcode")
	if err != nil {
		t.Fatalf("GET live server failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	if err := srv.Stop(context.Background()); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if srv.Running() {
		t.Fatal("expected Running() == false after Stop")
	}
}
