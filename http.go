package notideus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const version = "1.3.0"

type apiRequest struct {
	method string
	path   string
	query  url.Values
	body   any  // struct or map; nil for no body
	noAuth bool // suppress the Authorization header (public routes on a keyed client)

	idempotencyKey string // sent as the Idempotency-Key header, for endpoints that read it there
	idempotent     bool   // the API makes this POST safe to repeat in some other way
}

func (c *Client) do(ctx context.Context, req apiRequest, out any) error {
	idempotent := req.method != http.MethodPost || req.idempotent ||
		strings.TrimSpace(req.idempotencyKey) != "" || hasIdempotencyKey(req.body)

	var bodyBytes []byte
	if req.body != nil {
		b, err := json.Marshal(req.body)
		if err != nil {
			return fmt.Errorf("notideus: encode request: %w", err)
		}
		bodyBytes = b
	}

	var lastErr error
	for attempt := 0; ; attempt++ {
		err := c.attempt(ctx, req, bodyBytes, out)
		if err == nil {
			return nil
		}
		lastErr = err
		if !idempotent || !isRetriable(err) || attempt >= c.maxRetries {
			return lastErr
		}
		delay := retryDelay(err, attempt)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (c *Client) attempt(ctx context.Context, req apiRequest, bodyBytes []byte, out any) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	u := c.baseURL + req.path
	if len(req.query) > 0 {
		u += "?" + req.query.Encode()
	}
	httpReq, err := http.NewRequestWithContext(ctx, req.method, u, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	httpReq.Header.Set("User-Agent", "notideus-go/"+version)
	if bodyBytes != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	if req.idempotencyKey != "" {
		httpReq.Header.Set("Idempotency-Key", req.idempotencyKey)
	}
	if !req.noAuth && c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return &NotideusError{Code: "network_error", Message: err.Error()}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return &NotideusError{Code: "network_error", Message: err.Error()}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return envelopeError(payload, resp.StatusCode, resp.Header)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(payload, out)
}

// doBinary downloads a binary endpoint (raw MIME, attachments, WhatsApp files): it mirrors
// attempt's request building (auth, user-agent, no body) but returns the raw
// response bytes instead of unmarshaling JSON. On a non-2xx status it runs
// the same envelope error path as do. There are no retries — callers can
// re-invoke. The filename is parsed from Content-Disposition ("" when the
// header is absent or unparseable); contentType is the Content-Type header
// ("" when absent).
func (c *Client) doBinary(ctx context.Context, req apiRequest) (data []byte, filename string, contentType string, err error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	u := c.baseURL + req.path
	if len(req.query) > 0 {
		u += "?" + req.query.Encode()
	}
	httpReq, err := http.NewRequestWithContext(ctx, req.method, u, nil)
	if err != nil {
		return nil, "", "", err
	}
	httpReq.Header.Set("User-Agent", "notideus-go/"+version)
	if !req.noAuth && c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, "", "", &NotideusError{Code: "network_error", Message: err.Error()}
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", "", &NotideusError{Code: "network_error", Message: err.Error()}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", "", envelopeError(payload, resp.StatusCode, resp.Header)
	}
	return payload, contentDispositionFilename(resp.Header.Get("Content-Disposition")), resp.Header.Get("Content-Type"), nil
}

var contentDispositionFilenameRe = regexp.MustCompile(`filename="?([^";]+)"?`)

// contentDispositionFilename extracts the filename from a Content-Disposition
// header value, or "" when absent or unparseable. A name with accents comes
// percent-encoded in filename*= (RFC 6266), which ParseMediaType decodes.
func contentDispositionFilename(v string) string {
	if _, params, err := mime.ParseMediaType(v); err == nil {
		return params["filename"]
	}
	m := contentDispositionFilenameRe.FindStringSubmatch(v)
	if m == nil {
		return ""
	}
	return m[1]
}

func envelopeError(payload []byte, status int, h http.Header) *NotideusError {
	var parsed struct {
		Error *struct {
			Code     string            `json:"code"`
			Message  string            `json:"message"`
			Reason   string            `json:"reason"`
			Fields   map[string]string `json:"fields"`
			Issues   []string          `json:"issues"`
			Filename string            `json:"filename"`
			Index    *int              `json:"index"`
		} `json:"error"`
	}
	code, message := "unknown_error", fmt.Sprintf("HTTP %d", status)
	var reason string
	var fields map[string]string
	var issues []string
	var filename string
	var index *int
	if json.Unmarshal(payload, &parsed) == nil && parsed.Error != nil {
		if parsed.Error.Code != "" {
			code = parsed.Error.Code
		}
		if parsed.Error.Message != "" {
			message = parsed.Error.Message
		}
		reason = parsed.Error.Reason
		fields, issues = parsed.Error.Fields, parsed.Error.Issues
		filename, index = parsed.Error.Filename, parsed.Error.Index
	}
	e := &NotideusError{Code: code, Message: message, Status: status, Reason: reason, Fields: fields, Issues: issues,
		Filename: filename, Index: index, Details: errorDetails(payload)}
	if ra := h.Get("Retry-After"); ra != "" {
		if n, err := strconv.Atoi(ra); err == nil {
			e.RetryAfter = n
		}
	}
	return e
}

// errorDetails keeps what the envelope says beyond the fields of
// NotideusError, or nil when it says nothing more.
func errorDetails(payload []byte) map[string]any {
	var parsed struct {
		Error map[string]any `json:"error"`
	}
	if json.Unmarshal(payload, &parsed) != nil {
		return nil
	}
	for _, named := range []string{"code", "message", "reason", "fields", "issues", "filename", "index"} {
		delete(parsed.Error, named)
	}
	if len(parsed.Error) == 0 {
		return nil
	}
	return parsed.Error
}

func hasIdempotencyKey(body any) bool {
	if body == nil {
		return false
	}
	b, err := json.Marshal(body)
	if err != nil {
		return false
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return false
	}
	v, ok := m["idempotency_key"]
	return ok && v != nil
}

func isRetriable(err error) bool {
	var ne *NotideusError
	if !errors.As(err, &ne) {
		return false
	}
	if ne.Code == "network_error" {
		return true
	}
	return ne.Status == 429 || ne.Status >= 500
}

func retryDelay(err error, attempt int) time.Duration {
	var ne *NotideusError
	if errors.As(err, &ne) && ne.RetryAfter > 0 {
		return time.Duration(ne.RetryAfter) * time.Second
	}
	d := time.Second << attempt
	if d > 8*time.Second {
		d = 8 * time.Second
	}
	return d + time.Duration(rand.Intn(250))*time.Millisecond
}
