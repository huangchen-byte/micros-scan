package uploader

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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

	err := up.UploadWithRetry(context.Background(), srv.URL, raw, "CODE123_demo.png", "/home/lmode/files/uploadFiles", time.Second, time.Second, 2, nil)
	if err != nil {
		t.Fatalf("expected nil error on 200, got %v", err)
	}
	if gotCT != "application/json; charset=UTF-8" {
		t.Fatalf("unexpected Content-Type: %q", gotCT)
	}
	if got.Result != "CODE123_demo.png" {
		t.Fatalf("unexpected result field: %q", got.Result)
	}
	if got.UploadPath != "/home/lmode/files/uploadFiles" {
		t.Fatalf("unexpected uploadPath field: %q", got.UploadPath)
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

	err := up.UploadWithRetry(context.Background(), srv.URL, []byte("x"), "QR_test.png", "/home/lmode/files/uploadFiles", time.Second, time.Second, 3, nil)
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

	err := up.UploadWithRetry(context.Background(), srv.URL, []byte("x"), "QR_test.png", "/home/lmode/files/uploadFiles", time.Second, time.Second, 2, nil)
	if err == nil {
		t.Fatal("expected error after exhausting retries")
	}
	if attempts.Load() != 3 {
		t.Fatalf("expected 3 total attempts (1 + 2 retries), got %d", attempts.Load())
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = up.UploadWithRetry(ctx, srv.URL, []byte("x"), "QR_test.png", "/home/lmode/files/uploadFiles", time.Second, time.Second, 3, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestTestEndpointStatuses(t *testing.T) {
	t.Run("200 OK", func(t *testing.T) {
		var gotMethod string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		res, err := TestEndpoint(context.Background(), srv.URL, time.Second, time.Second)
		if err != nil {
			t.Fatalf("expected nil error on 200, got %v", err)
		}
		if gotMethod != http.MethodHead {
			t.Fatalf("expected HEAD request, got %q", gotMethod)
		}
		if res.StatusCode != http.StatusOK || !strings.Contains(res.Message, "连接成功：服务可用，接口存在") {
			t.Fatalf("unexpected probe result: %+v", res)
		}
	})

	t.Run("405 Method Not Allowed treated as reachable", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusMethodNotAllowed)
		}))
		defer srv.Close()

		res, err := TestEndpoint(context.Background(), srv.URL, time.Second, time.Second)
		if err != nil {
			t.Fatalf("expected nil error on 405, got %v", err)
		}
		if res.StatusCode != http.StatusMethodNotAllowed || !strings.Contains(res.Message, "连接成功：服务可用，接口存在") || strings.Contains(res.Message, "405") {
			t.Fatalf("unexpected probe result: %+v", res)
		}
	})

	t.Run("404 Not Found fails", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()

		res, err := TestEndpoint(context.Background(), srv.URL, time.Second, time.Second)
		if err == nil || !strings.Contains(err.Error(), "接口不存在") || !strings.Contains(err.Error(), "404") {
			t.Fatalf("expected 404 error, got res=%+v err=%v", res, err)
		}
	})

	t.Run("401 Unauthorized fails", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv.Close()

		res, err := TestEndpoint(context.Background(), srv.URL, time.Second, time.Second)
		if err == nil || !strings.Contains(err.Error(), "访问被拒绝") || !strings.Contains(err.Error(), "401") {
			t.Fatalf("expected 401 error, got res=%+v err=%v", res, err)
		}
	})

	t.Run("500 Internal Server Error fails", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		res, err := TestEndpoint(context.Background(), srv.URL, time.Second, time.Second)
		if err == nil || !strings.Contains(err.Error(), "服务异常") || !strings.Contains(err.Error(), "500") {
			t.Fatalf("expected 500 error, got res=%+v err=%v", res, err)
		}
	})

	t.Run("empty URL fails", func(t *testing.T) {
		if _, err := TestEndpoint(context.Background(), "   ", time.Second, time.Second); err == nil {
			t.Fatal("expected error for empty URL")
		}
	})
}
