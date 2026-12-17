package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/FREEZONEX/Tier0-cli/internal/apierr"
	"github.com/FREEZONEX/Tier0-cli/internal/errs"
)

// SafeRedirectPolicy enforces Go's default 10-redirect bound while stripping
// credential headers (x-api-key, Authorization, Cookie) on cross-origin
// redirects or HTTPS-to-HTTP scheme downgrades so API keys never leak to
// external storage hosts or redirect targets.
func SafeRedirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if len(via) > 0 && !sameOrigin(via[0].URL, req.URL) {
		req.Header.Del("x-api-key")
		req.Header.Del("Authorization")
		req.Header.Del("Cookie")
	}
	return nil
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	if !strings.EqualFold(a.Scheme, b.Scheme) {
		return false
	}
	return strings.EqualFold(normalizedHostPort(a), normalizedHostPort(b))
}

func normalizedHostPort(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	if port == "" {
		return host
	}
	return net.JoinHostPort(host, port)
}

// Client is an HTTP API client.
type Client struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

// New creates an API client.
func New(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		client: &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: SafeRedirectPolicy,
		},
	}
}

// DoAPI calls an API endpoint.
func (c *Client) DoAPI(ctx context.Context, endpoint, method, body string, debug bool) (string, error) {
	if strings.TrimSpace(method) == "" {
		return "", errs.New(errs.CategoryInternal, 0, "request method is empty").
			WithSubtype(errs.SubtypeFailedPrecondition)
	}

	url := c.baseURL + endpoint
	var bodyReader io.Reader
	if body != "" {
		bodyReader = bytes.NewReader([]byte(body))
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return "", errs.New(errs.CategoryInternal, 0, "failed to build request: "+err.Error())
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tier0-Source", "tier0-cli")
	if c.apiKey != "" {
		req.Header.Set("x-api-key", c.apiKey)
	}

	if debug {
		fmt.Fprintf(os.Stderr, "[debug] ---------- HTTP Request ----------\n")
		fmt.Fprintf(os.Stderr, "[debug] %s %s\n", req.Method, req.URL.String())
		for key, values := range req.Header {
			for _, v := range values {
				if strings.EqualFold(key, "x-api-key") {
					v = v[:min(len(v), 8)] + "..."
				}
				fmt.Fprintf(os.Stderr, "[debug] %s: %s\n", key, v)
			}
		}
		if body != "" {
			fmt.Fprintf(os.Stderr, "[debug] Body: %s\n", redactDebugPayload(body))
		}
		fmt.Fprintf(os.Stderr, "[debug] ----------------------------------\n")
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return "", errs.New(errs.CategoryNetwork, 0, "request failed: "+err.Error()).
			WithHint("Check network connectivity and the base URL.", "tier0 config").
			WithRetryable()
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", errs.New(errs.CategoryNetwork, 0, "failed to read response: "+err.Error()).WithRetryable()
	}

	if debug {
		debugBody := redactDebugPayload(string(respBody))
		fmt.Fprintf(os.Stderr, "[debug] ---------- HTTP Response ---------\n")
		fmt.Fprintf(os.Stderr, "[debug] Status: %d %s\n", resp.StatusCode, resp.Status)
		if len(debugBody) > 4096 {
			fmt.Fprintf(os.Stderr, "[debug] Body: %s... (%d bytes truncated)\n", debugBody[:4096], len(debugBody))
		} else {
			fmt.Fprintf(os.Stderr, "[debug] Body: %s\n", debugBody)
		}
		fmt.Fprintf(os.Stderr, "[debug] ----------------------------------\n")
	}

	if resp.StatusCode >= 400 {
		return "", apierr.New(resp.StatusCode, string(respBody))
	}

	return string(respBody), nil
}

// StreamSSE opens a long-lived Server-Sent Events response.
// The caller owns resp.Body and must close it.
func (c *Client) StreamSSE(ctx context.Context, endpoint string, debug bool) (*http.Response, error) {
	url := c.baseURL + endpoint
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errs.New(errs.CategoryInternal, 0, "failed to build request: "+err.Error())
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("X-Tier0-Source", "tier0-cli")
	if c.apiKey != "" {
		req.Header.Set("x-api-key", c.apiKey)
	}
	if debug {
		fmt.Fprintf(os.Stderr, "[debug] ---------- HTTP Request ----------\n")
		fmt.Fprintf(os.Stderr, "[debug] %s %s\n", req.Method, req.URL.String())
		fmt.Fprintf(os.Stderr, "[debug] Accept: text/event-stream\n")
		fmt.Fprintf(os.Stderr, "[debug] ----------------------------------\n")
	}
	streamClient := &http.Client{Transport: c.client.Transport}
	resp, err := streamClient.Do(req)
	if err != nil {
		return nil, errs.New(errs.CategoryNetwork, 0, "request failed: "+err.Error()).
			WithHint("Check network connectivity and the base URL.", "tier0 config").
			WithRetryable()
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		body, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return nil, errs.New(errs.CategoryNetwork, 0, "failed to read response: "+readErr.Error()).WithRetryable()
		}
		return nil, apierr.New(resp.StatusCode, string(body))
	}
	return resp, nil
}

func redactDebugPayload(raw string) string {
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return raw
	}
	redactDebugValue(value)
	data, err := json.Marshal(value)
	if err != nil {
		return "<debug body redacted>"
	}
	return string(data)
}

func redactDebugValue(value any) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if sensitiveDebugKey(key) {
				typed[key] = "***"
				continue
			}
			redactDebugValue(child)
		}
	case []any:
		for _, child := range typed {
			redactDebugValue(child)
		}
	}
}

func sensitiveDebugKey(key string) bool {
	normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(key))
	return strings.Contains(normalized, "password") ||
		strings.Contains(normalized, "secret") ||
		strings.Contains(normalized, "token") ||
		normalized == "apikey" || normalized == "authorization" || normalized == "privatekey"
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
