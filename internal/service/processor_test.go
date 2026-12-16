package service

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/oned"

	"micros-scan/internal/config"
	"micros-scan/internal/recognizer"
	"micros-scan/internal/recognizer/barcode"
	"micros-scan/internal/uploader"
)

func writeBarcodePNG(t *testing.T, path string, code string) {
	t.Helper()
	enc := oned.NewCode128Writer()
	bm, err := enc.Encode(code, gozxing.BarcodeFormat_CODE_128, 300, 80, nil)
	if err != nil {
		t.Fatal(err)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, 400, 140))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(canvas, image.Rect(50, 30, 50+bm.GetWidth(), 30+bm.GetHeight()), bm, image.Point{}, draw.Src)

	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeBlankPNG(t *testing.T, path string) {
	t.Helper()
	canvas := image.NewRGBA(image.Rect(0, 0, 100, 100))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("condition not satisfied before timeout")
}

func TestManagerFullLifecycleArchiveAndRetry(t *testing.T) {
	tmp := t.TempDir()
	watchDir := filepath.Join(tmp, "watch")
	backDir := filepath.Join(tmp, "back")

	var mu sync.Mutex
	var uploadedResults []string
	var failUpload atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failUpload.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var body struct {
			Image  string `json:"image"`
			Result string `json:"result"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		uploadedResults = append(uploadedResults, body.Result)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Listen.ReadPath = watchDir
	cfg.Listen.BackPath = backDir
	cfg.Listen.UploadURL = srv.URL
	cfg.Listen.PollIntervalMS = 100
	cfg.Listen.StableCheckDelayMS = 10
	cfg.Listen.StableCheckRetries = 2
	cfg.Listen.UploadRetryCount = 0
	cfg.QRCode.Enabled = false
	cfg.Barcode.Width = 0 // full-image barcode scan
	cfg.Barcode.Height = 0

	barRec := barcode.NewRecognizer(cfg.Barcode.Formats, true, nil)
	pipeline := recognizer.NewPipeline(nil, barRec, cfg, nil)
	up := uploader.NewHTTPUploader(nil)
	up.BackoffBase = 5 * time.Millisecond

	mgr := NewManager(cfg, pipeline, up, nil)
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatalf("Manager.Start failed: %v", err)
	}
	defer mgr.Stop()

	// 1. Happy path barcode -> upload_success_ with _B suffix.
	writeBarcodePNG(t, filepath.Join(watchDir, "doc1.png"), "ORDER-101")
	waitUntil(t, 3*time.Second, func() bool {
		_, st := mgr.Snapshot()
		return st.Success == 1
	})

	if _, err := os.Stat(filepath.Join(backDir, "upload_success_doc1.png")); err != nil {
		t.Fatalf("expected upload_success_doc1.png in backDir: %v", err)
	}

	mu.Lock()
	if len(uploadedResults) != 1 || uploadedResults[0] != "ORDER-101_B_doc1.png" {
		t.Fatalf("unexpected uploaded result name: %v", uploadedResults)
	}
	mu.Unlock()

	// 2. Unrecognizable image -> error_ prefix.
	writeBlankPNG(t, filepath.Join(watchDir, "blank.png"))
	waitUntil(t, 3*time.Second, func() bool {
		_, st := mgr.Snapshot()
		return st.Error == 1
	})
	if _, err := os.Stat(filepath.Join(backDir, "error_blank.png")); err != nil {
		t.Fatalf("expected error_blank.png in backDir: %v", err)
	}

	// 3. Upload failure -> upload_failed_ prefix, then recover via RetryRecord.
	failUpload.Store(true)
	writeBarcodePNG(t, filepath.Join(watchDir, "doc2.png"), "ORDER-202")
	waitUntil(t, 3*time.Second, func() bool {
		_, st := mgr.Snapshot()
		return st.Failed == 1
	})
	if _, err := os.Stat(filepath.Join(backDir, "upload_failed_doc2.png")); err != nil {
		t.Fatalf("expected upload_failed_doc2.png in backDir: %v", err)
	}

	recs, _ := mgr.Snapshot()
	var failedID string
	for _, r := range recs {
		if r.Status == StatusFailed {
			failedID = r.ID
			break
		}
	}
	if failedID == "" {
		t.Fatal("expected failed record id")
	}

	failUpload.Store(false)
	if err := mgr.RetryRecord(failedID); err != nil {
		t.Fatalf("RetryRecord failed: %v", err)
	}
	waitUntil(t, 3*time.Second, func() bool {
		_, st := mgr.Snapshot()
		return st.Success == 2 && st.Failed == 0
	})
	if _, err := os.Stat(filepath.Join(backDir, "upload_success_doc2.png")); err != nil {
		t.Fatalf("expected retried archive upload_success_doc2.png: %v", err)
	}

	// 4. Collision safety: drop another doc1.png -> should not overwrite existing upload_success_doc1.png.
	writeBarcodePNG(t, filepath.Join(watchDir, "doc1.png"), "ORDER-101")
	waitUntil(t, 3*time.Second, func() bool {
		_, st := mgr.Snapshot()
		return st.Success == 3
	})
	entries, err := os.ReadDir(backDir)
	if err != nil {
		t.Fatal(err)
	}
	var doc1Backups int
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".png" && len(e.Name()) >= len("upload_success_doc1") && e.Name()[:len("upload_success_doc1")] == "upload_success_doc1" {
			doc1Backups++
		}
	}
	if doc1Backups != 2 {
		t.Fatalf("expected 2 non-overwritten backups for doc1.png, got %d", doc1Backups)
	}
}

func TestArchiveDeletesSourceWhenBackPathEmpty(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "temp.png")
	writeBlankPNG(t, src)

	archived, err := archiveFile(src, "", prefixError, "temp.png")
	if err != nil {
		t.Fatalf("archiveFile failed: %v", err)
	}
	if archived != "" {
		t.Fatalf("expected empty archived path, got %q", archived)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("expected source file deleted when backPath empty")
	}
}
