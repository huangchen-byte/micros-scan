package uploader

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestUploadWithRetrySuccessAndPayloadContract(t *testing.T) {
	var got uploadPayload
	var gotCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCT = r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("decode request json: %v", err)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	up := NewHTTPUploader(nil)
	up.BackoffBase = 5 * time.Millisecond
	raw := []byte("hello-image-bytes")

	err := up.UploadWithRetry(context.Background(), srv.URL, raw, "CODE123_demo.png", time.Second, time.Second, 2, nil)
	if err != nil {
		t.Fatalf("expected nil error on 200, got %v", err)
	}
	if gotCT != "application/json; charset=UTF-8" {
		t.Fatalf("unexpected Content-Type: %q", gotCT)
	}
	if got.Result != "CODE123_demo.png" {
		t.Fatalf("unexpected result field: %q", got.Result)
	}
	if got.Image != base64.StdEncoding.EncodeToString(raw) {
		t.Fatalf("unexpected base64 image field: %q", got.Image)
	}
}

func TestUploadWithRetryTransientThenSuccess(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("temporary failure"))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	up := NewHTTPUploader(nil)
	up.BackoffBase = 5 * time.Millisecond

	err := up.UploadWithRetry(context.Background(), srv.URL, []byte("x"), "QR_test.png", time.Second, time.Second, 3, nil)
	if err != nil {
		t.Fatalf("expected retry to succeed on 3rd attempt, got %v", err)
	}
	if attempts.Load() != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts.Load())
	}
}

func TestUploadWithRetryExhaustedAndCancel(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("bad gateway"))
	}))
	defer srv.Close()

	up := NewHTTPUploader(nil)
	up.BackoffBase = 5 * time.Millisecond

	err := up.UploadWithRetry(context.Background(), srv.URL, []byte("x"), "QR_test.png", time.Second, time.Second, 2, nil)
	if err == nil {
		t.Fatal("expected error after exhausting retries")
	}
	if attempts.Load() != 3 {
		t.Fatalf("expected 3 total attempts (1 + 2 retries), got %d", attempts.Load())
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = up.UploadWithRetry(ctx, srv.URL, []byte("x"), "QR_test.png", time.Second, time.Second, 3, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
