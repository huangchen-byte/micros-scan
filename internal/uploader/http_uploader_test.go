package uploader

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestUploadSuccessAndPayloadContract(t *testing.T) {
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
	defer up.Close()
	up.BackoffBase = 5 * time.Millisecond
	raw := []byte("hello-image-bytes")

	err := up.Upload(context.Background(), UploadRequest{
		URL:            srv.URL,
		RawImage:       raw,
		FileName:       "CODE123_demo.png",
		RemoteSavePath: "/home/lmode/files/uploadFiles",
		ConnectTimeout: time.Second,
		ReadTimeout:    time.Second,
		RetryCount:     2,
	})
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

func TestUploadTransientThenSuccess(t *testing.T) {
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
	defer up.Close()
	up.BackoffBase = 5 * time.Millisecond

	err := up.Upload(context.Background(), UploadRequest{
		URL:            srv.URL,
		RawImage:       []byte("x"),
		FileName:       "QR_test.png",
		RemoteSavePath: "/home/lmode/files/uploadFiles",
		ConnectTimeout: time.Second,
		ReadTimeout:    time.Second,
		RetryCount:     3,
	})
	if err != nil {
		t.Fatalf("expected retry to succeed on 3rd attempt, got %v", err)
	}
	if attempts.Load() != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts.Load())
	}
}

func TestUploadExhaustedAndCancel(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("bad gateway"))
	}))
	defer srv.Close()

	up := NewHTTPUploader(nil)
	defer up.Close()
	up.BackoffBase = 5 * time.Millisecond

	err := up.Upload(context.Background(), UploadRequest{
		URL:            srv.URL,
		RawImage:       []byte("x"),
		FileName:       "QR_test.png",
		RemoteSavePath: "/home/lmode/files/uploadFiles",
		ConnectTimeout: time.Second,
		ReadTimeout:    time.Second,
		RetryCount:     2,
	})
	if err == nil {
		t.Fatal("expected error after exhausting retries")
	}
	if attempts.Load() != 3 {
		t.Fatalf("expected 3 total attempts (1 + 2 retries), got %d", attempts.Load())
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = up.Upload(ctx, UploadRequest{
		URL:            srv.URL,
		RawImage:       []byte("x"),
		FileName:       "QR_test.png",
		RemoteSavePath: "/home/lmode/files/uploadFiles",
		ConnectTimeout: time.Second,
		ReadTimeout:    time.Second,
		RetryCount:     3,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestHTTPUploaderReusesKeepAliveConnections(t *testing.T) {
	var mu sync.Mutex
	addrs := make(map[string]int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		addrs[r.RemoteAddr]++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	up := NewHTTPUploader(nil)
	for i := 0; i < 3; i++ {
		err := up.Upload(context.Background(), UploadRequest{
			URL:            srv.URL,
			RawImage:       []byte("keep-alive"),
			FileName:       "KA_test.png",
			RemoteSavePath: "/home/lmode/files/uploadFiles",
			ConnectTimeout: time.Second,
			ReadTimeout:    time.Second,
		})
		if err != nil {
			t.Fatalf("upload %d failed: %v", i+1, err)
		}
	}

	mu.Lock()
	uniqueAddrs := len(addrs)
	mu.Unlock()
	if uniqueAddrs != 1 {
		t.Fatalf("expected 3 consecutive uploads to reuse 1 TCP connection, got %d (%v)", uniqueAddrs, addrs)
	}

	up.mu.Lock()
	poolSize := len(up.clients)
	up.mu.Unlock()
	if poolSize != 1 {
		t.Fatalf("expected 1 pooled transport entry, got %d", poolSize)
	}

	// Close must be idempotent and nil-safe.
	up.Close()
	up.Close()
	var nilUploader *HTTPUploader
	nilUploader.Close()

	up.mu.Lock()
	cleared := up.clients == nil
	up.mu.Unlock()
	if !cleared {
		t.Fatal("expected transport pool to be cleared after Close")
	}
}

func TestProbeStatuses(t *testing.T) {
	up := NewHTTPUploader(nil)
	defer up.Close()

	t.Run("200 OK", func(t *testing.T) {
		var gotMethod string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		res, err := up.Probe(context.Background(), ProbeRequest{
			URL:            srv.URL,
			ConnectTimeout: time.Second,
			ReadTimeout:    time.Second,
		})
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

		res, err := up.Probe(context.Background(), ProbeRequest{
			URL:            srv.URL,
			ConnectTimeout: time.Second,
			ReadTimeout:    time.Second,
		})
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

		res, err := up.Probe(context.Background(), ProbeRequest{
			URL:            srv.URL,
			ConnectTimeout: time.Second,
			ReadTimeout:    time.Second,
		})
		if err == nil || !strings.Contains(err.Error(), "接口不存在") || !strings.Contains(err.Error(), "404") {
			t.Fatalf("expected 404 error, got res=%+v err=%v", res, err)
		}
	})

	t.Run("401 Unauthorized fails", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv.Close()

		res, err := up.Probe(context.Background(), ProbeRequest{
			URL:            srv.URL,
			ConnectTimeout: time.Second,
			ReadTimeout:    time.Second,
		})
		if err == nil || !strings.Contains(err.Error(), "访问被拒绝") || !strings.Contains(err.Error(), "401") {
			t.Fatalf("expected 401 error, got res=%+v err=%v", res, err)
		}
	})

	t.Run("500 Internal Server Error fails", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		res, err := up.Probe(context.Background(), ProbeRequest{
			URL:            srv.URL,
			ConnectTimeout: time.Second,
			ReadTimeout:    time.Second,
		})
		if err == nil || !strings.Contains(err.Error(), "服务异常") || !strings.Contains(err.Error(), "500") {
			t.Fatalf("expected 500 error, got res=%+v err=%v", res, err)
		}
	})

	t.Run("empty URL fails", func(t *testing.T) {
		if _, err := up.Probe(context.Background(), ProbeRequest{
			URL:            "   ",
			ConnectTimeout: time.Second,
			ReadTimeout:    time.Second,
		}); err == nil {
			t.Fatal("expected error for empty URL")
		}
	})
}

func TestTestEndpointCompatibility(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			t.Fatalf("expected HEAD request, got %q", r.Method)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	res, err := TestEndpoint(context.Background(), srv.URL, time.Second, time.Second)
	if err != nil {
		t.Fatalf("expected TestEndpoint to succeed, got %v", err)
	}
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Message, "连接成功：服务可用，接口存在") {
		t.Fatalf("unexpected TestEndpoint result: %+v", res)
	}
}
