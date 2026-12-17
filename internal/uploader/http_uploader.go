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
	"time"
)

type uploadPayload struct {
	Image      string `json:"image"`
	Result     string `json:"result"`
	UploadPath string `json:"uploadPath"`
}

// HTTPUploader sends recognized image payloads to the remote business endpoint.
type HTTPUploader struct {
	BackoffBase time.Duration
	Logger      *slog.Logger
}

// NewHTTPUploader creates an HTTPUploader with default exponential backoff (500ms).
func NewHTTPUploader(logger *slog.Logger) *HTTPUploader {
	if logger == nil {
		logger = slog.Default()
	}
	return &HTTPUploader{
		BackoffBase: 500 * time.Millisecond,
		Logger:      logger,
	}
}

// UploadWithRetry POSTs {"image": base64, "result": uploadFileName, "uploadPath": uploadPath} to targetURL.
// Only HTTP 200 is treated as success; non-200 responses and transport errors trigger
// up to retryCount retries with exponential backoff.
func (u *HTTPUploader) UploadWithRetry(
	ctx context.Context,
	targetURL string,
	rawImage []byte,
	uploadFileName string,
	uploadPath string,
	connectTimeout time.Duration,
	readTimeout time.Duration,
	retryCount int,
	log *slog.Logger,
) error {
	if log == nil {
		log = u.Logger
		if log == nil {
			log = slog.Default()
		}
	}
	if strings.TrimSpace(targetURL) == "" {
		return fmt.Errorf("upload url is empty")
	}
	if connectTimeout <= 0 {
		connectTimeout = time.Second
	}
	if readTimeout <= 0 {
		readTimeout = 5 * time.Second
	}
	if retryCount < 0 {
		retryCount = 0
	}
	backoff := u.BackoffBase
	if backoff <= 0 {
		backoff = 500 * time.Millisecond
	}

	bodyBytes, err := json.Marshal(uploadPayload{
		Image:      base64.StdEncoding.EncodeToString(rawImage),
		Result:     uploadFileName,
		UploadPath: strings.TrimSpace(uploadPath),
	})
	if err != nil {
		return fmt.Errorf("marshal upload payload: %w", err)
	}

	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout: connectTimeout,
		}).DialContext,
		ResponseHeaderTimeout: readTimeout,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   connectTimeout + readTimeout,
	}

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

		lastErr = u.sendOnce(ctx, client, targetURL, bodyBytes, uploadFileName, log)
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

// TestEndpoint probes targetURL with an HTTP HEAD request so POST-only business endpoints
// are verified for network/TLS/route reachability without submitting fake payload data.
// HTTP 2xx and 405 Method Not Allowed are treated as reachable.
func TestEndpoint(
	ctx context.Context,
	targetURL string,
	connectTimeout time.Duration,
	readTimeout time.Duration,
) (ProbeResult, error) {
	trimmed := strings.TrimSpace(targetURL)
	if trimmed == "" {
		return ProbeResult{}, fmt.Errorf("远程上传地址为空")
	}
	if connectTimeout <= 0 {
		connectTimeout = time.Second
	}
	if readTimeout <= 0 {
		readTimeout = 5 * time.Second
	}

	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout: connectTimeout,
		}).DialContext,
		ResponseHeaderTimeout: readTimeout,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   connectTimeout + readTimeout,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, trimmed, nil)
	if err != nil {
		return ProbeResult{}, fmt.Errorf("构建测试请求失败: %w", err)
	}

	start := time.Now()
	resp, err := client.Do(req)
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
