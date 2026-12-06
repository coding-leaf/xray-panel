package agent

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
	"strings"
	"time"
)

const (
	defaultHTTPTimeout   = 15 * time.Second
	maxSyncResponseBytes = 16 << 20 // 16 MiB
	maxErrorBodyPreview  = 512
)

// Client communicates with the Master control plane over HTTPS using a Bearer token.
type Client struct {
	baseURL    string
	syncURL    string
	token      string
	httpClient *http.Client
}

// NewClient constructs an agent HTTP client targeting masterURL/api/agent/sync.
func NewClient(masterURL, token string, httpClient *http.Client) (*Client, error) {
	base := strings.TrimRight(strings.TrimSpace(masterURL), "/")
	if base == "" {
		return nil, errors.New("master url is required")
	}
	tok := strings.TrimSpace(token)
	if tok == "" {
		return nil, errors.New("agent token is required")
	}
	if httpClient == nil {
		httpClient = newDefaultHTTPClient()
	}
	return &Client{
		baseURL:    base,
		syncURL:    base + "/api/agent/sync",
		token:      tok,
		httpClient: httpClient,
	}, nil
}

func newDefaultHTTPClient() *http.Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		DisableCompression:    false,
	}
	return &http.Client{
		Timeout:   defaultHTTPTimeout,
		Transport: transport,
	}
}

func (c *Client) postJSON(ctx context.Context, endpoint, label string, payloadObj any) ([]byte, error) {
	payload, err := json.Marshal(payloadObj)
	if err != nil {
		return nil, fmt.Errorf("marshal %s: %w", label, err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create %s http request: %w", label, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("post %s: %w", label, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSyncResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read %s response body: %w", label, err)
	}

	if resp.StatusCode != http.StatusOK {
		preview := strings.TrimSpace(string(body))
		if len(preview) > maxErrorBodyPreview {
			preview = preview[:maxErrorBodyPreview] + "..."
		}
		return nil, fmt.Errorf("master %s returned status %d: %s", label, resp.StatusCode, preview)
	}
	return body, nil
}

// Sync posts a heartbeat and optional traffic batch to Master and decodes the SyncResponse.
func (c *Client) Sync(ctx context.Context, req *SyncRequest) (*SyncResponse, error) {
	if req == nil {
		return nil, errors.New("sync request is nil")
	}

	body, err := c.postJSON(ctx, c.syncURL, "sync", req)
	if err != nil {
		return nil, err
	}

	var syncResp SyncResponse
	if err := json.Unmarshal(body, &syncResp); err != nil {
		return nil, fmt.Errorf("decode sync response: %w", err)
	}
	if !syncResp.OK {
		return nil, errors.New("master sync response ok=false")
	}
	return &syncResp, nil
}

// ReportCommandResult immediately reports a completed asynchronous command result to Master.
func (c *Client) ReportCommandResult(ctx context.Context, res *CommandResult) error {
	if res == nil || strings.TrimSpace(res.ID) == "" {
		return errors.New("command result and id are required")
	}

	endpoint := c.baseURL + "/api/agent/commands/" + url.PathEscape(strings.TrimSpace(res.ID)) + "/result"
	_, err := c.postJSON(ctx, endpoint, "command result", res)
	return err
}
