package uploader

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type uploadPayload struct {
	Image      string `json:"image"`
	Result     string `json:"result"`
	UploadPath string `json:"uploadPath"`
}

// UploadRequest describes a single image upload operation with retry and timeout policy.
type UploadRequest struct {
	URL            string
	RawImage       []byte
	FileName       string
	RemoteSavePath string
	ConnectTimeout time.Duration
	ReadTimeout    time.Duration
	RetryCount     int
	Logger         *slog.Logger
}

// ProbeRequest describes a non-destructive HTTP HEAD endpoint connectivity check.
type ProbeRequest struct {
	URL            string
	ConnectTimeout time.Duration
	ReadTimeout    time.Duration
}

type transportKey struct {
	connectTimeout time.Duration
	readTimeout    time.Duration
}

type pooledClient struct {
	client    *http.Client
	transport *http.Transport
}

var defaultProbeUploader = NewHTTPUploader(nil)

// HTTPUploader sends recognized image payloads to the remote business endpoint.
type HTTPUploader struct {
	BackoffBase time.Duration
	Logger      *slog.Logger

	mu      sync.Mutex
	clients map[transportKey]pooledClient
}

// NewHTTPUploader creates an HTTPUploader with default exponential backoff (500ms).
func NewHTTPUploader(logger *slog.Logger) *HTTPUploader {
	if logger == nil {
		logger = slog.Default()
	}
	return &HTTPUploader{
		BackoffBase: 500 * time.Millisecond,
		Logger:      logger,
		clients:     make(map[transportKey]pooledClient),
	}
}

func (u *HTTPUploader) clientFor(connectTimeout, readTimeout time.Duration) *http.Client {
	if connectTimeout <= 0 {
		connectTimeout = time.Second
	}
	if readTimeout <= 0 {
		readTimeout = 5 * time.Second
	}
	key := transportKey{
		connectTimeout: connectTimeout,
		readTimeout:    readTimeout,
	}

	u.mu.Lock()
	defer u.mu.Unlock()
	if u.clients == nil {
		u.clients = make(map[transportKey]pooledClient)
	}
	if entry, ok := u.clients[key]; ok {
		return entry.client
	}

	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout: connectTimeout,
		}).DialContext,
		ResponseHeaderTimeout: readTimeout,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   connectTimeout + readTimeout,
	}
	u.clients[key] = pooledClient{
		client:    client,
		transport: transport,
	}
	return client
}

// Close closes idle connections on all cached transports and clears the pool.
func (u *HTTPUploader) Close() {
	if u == nil {
		return
	}
	u.mu.Lock()
	clients := u.clients
	u.clients = nil
	u.mu.Unlock()

	for _, entry := range clients {
		if entry.transport != nil {
			entry.transport.CloseIdleConnections()
		}
	}
}

// Upload POSTs {"image": base64, "result": FileName, "uploadPath": RemoteSavePath} to req.URL.
// Only HTTP 200 is treated as success; non-200 responses and transport errors trigger
// up to req.RetryCount retries with exponential backoff.
func (u *HTTPUploader) Upload(ctx context.Context, req UploadRequest) error {
	log := req.Logger
	if log == nil {
		log = u.Logger
		if log == nil {
			log = slog.Default()
		}
	}
	targetURL := strings.TrimSpace(req.URL)
	if targetURL == "" {
		return fmt.Errorf("upload url is empty")
	}
	retryCount := req.RetryCount
	if retryCount < 0 {
		retryCount = 0
	}
	backoff := u.BackoffBase
	if backoff <= 0 {
		backoff = 500 * time.Millisecond
	}

	bodyBytes, err := json.Marshal(uploadPayload{
		Image:      base64.StdEncoding.EncodeToString(req.RawImage),
		Result:     req.FileName,
		UploadPath: strings.TrimSpace(req.RemoteSavePath),
	})
	if err != nil {
		return fmt.Errorf("marshal upload payload: %w", err)
	}

	client := u.clientFor(req.ConnectTimeout, req.ReadTimeout)

	maxAttempts := 1 + retryCount
	var lastErr error

	for attempt := 0; attempt < maxAttempts; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if attempt > 0 {
			wait := backoff << (attempt - 1)
			log.Warn("准备重试上传", slog.Int("attempt", attempt+1), slog.Int("max_attempts", maxAttempts), slog.Duration("wait", wait), slog.Any("last_error", lastErr))
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}

		lastErr = u.sendOnce(ctx, client, targetURL, bodyBytes, req.FileName, log)
		if lastErr == nil {
			return nil
		}
	}

	return lastErr
}

func (u *HTTPUploader) sendOnce(
	ctx context.Context,
	client *http.Client,
	targetURL string,
	bodyBytes []byte,
	uploadFileName string,
	log *slog.Logger,
) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return fmt.Errorf("build http request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")

	resp, err := client.Do(req)
	if err != nil {
		log.Error("HTTP 上传请求异常", slog.String("url", targetURL), slog.Any("error", err))
		return fmt.Errorf("http post failed: %w", err)
	}
	defer resp.Body.Close()

	respSnippetBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	respSnippet := strings.TrimSpace(string(respSnippetBytes))

	if resp.StatusCode == http.StatusOK {
		log.Info("文件上传成功", slog.String("result", uploadFileName), slog.Int("status", resp.StatusCode))
		return nil
	}

	log.Error("HTTP 上传返回非 200 状态",
		slog.String("url", targetURL),
		slog.Int("status", resp.StatusCode),
		slog.String("response", respSnippet),
	)
	return fmt.Errorf("http status %d: %s", resp.StatusCode, respSnippet)
}

// ProbeResult holds the outcome of a non-destructive remote upload endpoint connectivity check.
type ProbeResult struct {
	StatusCode int
	Duration   time.Duration
	Message    string
}

// Probe checks req.URL with an HTTP HEAD request using the uploader's pooled transport
// so POST-only business endpoints are verified for network/TLS/route reachability without
// submitting fake payload data. HTTP 2xx and 405 Method Not Allowed are treated as reachable.
func (u *HTTPUploader) Probe(ctx context.Context, req ProbeRequest) (ProbeResult, error) {
	trimmed := strings.TrimSpace(req.URL)
	if trimmed == "" {
		return ProbeResult{}, fmt.Errorf("远程上传地址为空")
	}

	client := u.clientFor(req.ConnectTimeout, req.ReadTimeout)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodHead, trimmed, nil)
	if err != nil {
		return ProbeResult{}, fmt.Errorf("构建测试请求失败: %w", err)
	}

	start := time.Now()
	resp, err := client.Do(httpReq)
	elapsed := time.Since(start)
	ms := elapsed.Milliseconds()
	if err != nil {
		var netErr net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
			return ProbeResult{Duration: elapsed}, fmt.Errorf("连接失败：请求超时（耗时 %dms）", ms)
		}
		return ProbeResult{Duration: elapsed}, fmt.Errorf("连接失败：无法访问服务（%v）", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))

	res := ProbeResult{
		StatusCode: resp.StatusCode,
		Duration:   elapsed,
	}
	switch {
	case (resp.StatusCode >= 200 && resp.StatusCode < 300) || resp.StatusCode == http.StatusMethodNotAllowed:
		res.Message = fmt.Sprintf("连接成功：服务可用，接口存在（耗时 %dms）", ms)
		return res, nil
	case resp.StatusCode == http.StatusNotFound:
		return res, fmt.Errorf("连接失败：服务可达，但接口不存在（HTTP 404，耗时 %dms）", ms)
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return res, fmt.Errorf("连接失败：服务可达，但访问被拒绝（HTTP %d，耗时 %dms）", resp.StatusCode, ms)
	case resp.StatusCode >= 500 && resp.StatusCode < 600:
		return res, fmt.Errorf("连接失败：服务异常（HTTP %d，耗时 %dms）", resp.StatusCode, ms)
	default:
		return res, fmt.Errorf("连接失败：接口返回异常状态（HTTP %d，耗时 %dms）", resp.StatusCode, ms)
	}
}

// TestEndpoint probes targetURL with an HTTP HEAD request so POST-only business endpoints
// are verified for network/TLS/route reachability without submitting fake payload data.
// HTTP 2xx and 405 Method Not Allowed are treated as reachable.
func TestEndpoint(
	ctx context.Context,
	targetURL string,
	connectTimeout time.Duration,
	readTimeout time.Duration,
) (ProbeResult, error) {
	return defaultProbeUploader.Probe(ctx, ProbeRequest{
		URL:            targetURL,
		ConnectTimeout: connectTimeout,
		ReadTimeout:    readTimeout,
	})
}
