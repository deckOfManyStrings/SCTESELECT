// Package cloud talks to the control plane: it fetches config, sends event
// batches and heartbeats through the agent Edge Functions. The agent only
// ever connects outward, and authenticates with its agent token; it never
// holds a Supabase key (CLAUDE.md rule 6).
package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client calls the agent-* Edge Functions.
type Client struct {
	// BaseURL is the functions endpoint, e.g.
	// http://127.0.0.1:54321/functions/v1 or https://<ref>.supabase.co/functions/v1
	BaseURL   string
	Token     string
	UserAgent string
	HTTP      *http.Client
}

// NewClient returns a client with sane timeouts.
func NewClient(baseURL, token, userAgent string) *Client {
	return &Client{
		BaseURL:   strings.TrimRight(baseURL, "/"),
		Token:     token,
		UserAgent: userAgent,
		HTTP:      &http.Client{Timeout: 15 * time.Second},
	}
}

// StatusError is a non-2xx response.
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("control plane returned %d: %s", e.Code, strings.TrimSpace(e.Body))
}

// Retryable reports whether trying again later can help. Network errors,
// 5xx, 408 and 429 are retryable; other 4xx mean the request itself is
// wrong (except 401, see Unauthorized).
func Retryable(err error) bool {
	var se *StatusError
	if !errors.As(err, &se) {
		return true // network, timeout, DNS...
	}
	return se.Code >= 500 || se.Code == http.StatusTooManyRequests || se.Code == http.StatusRequestTimeout
}

// Unauthorized reports a rejected agent token.
func Unauthorized(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Code == http.StatusUnauthorized
}

func (c *Client) do(ctx context.Context, method, fn string, body any, hdr map[string]string) (*http.Response, []byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+"/"+fn, rd)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("User-Agent", c.UserAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return resp, nil, err
	}
	if resp.StatusCode == http.StatusNotModified {
		return resp, data, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp, data, &StatusError{Code: resp.StatusCode, Body: truncate(string(data), 500)}
	}
	return resp, data, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// FetchConfig gets the agent's config. If etag matches the server's
// version it returns notModified=true and no body.
func (c *Client) FetchConfig(ctx context.Context, etag string) (raw []byte, newETag string, notModified bool, err error) {
	hdr := map[string]string{}
	if etag != "" {
		hdr["If-None-Match"] = etag
	}
	resp, data, err := c.do(ctx, http.MethodGet, "agent-config", nil, hdr)
	if err != nil {
		return nil, "", false, err
	}
	if resp.StatusCode == http.StatusNotModified {
		return nil, etag, true, nil
	}
	return data, resp.Header.Get("ETag"), false, nil
}

// IngestResult is the agent-events response.
type IngestResult struct {
	Accepted   int `json:"accepted"`
	Duplicates int `json:"duplicates"`
	Rejected   []struct {
		UID   string `json:"uid"`
		Error string `json:"error"`
	} `json:"rejected"`
}

// PostEvents sends one batch. events are already-encoded JSON objects.
func (c *Client) PostEvents(ctx context.Context, events []json.RawMessage) (IngestResult, error) {
	var res IngestResult
	_, data, err := c.do(ctx, http.MethodPost, "agent-events", map[string]any{"events": events}, nil)
	if err != nil {
		return res, err
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return res, fmt.Errorf("agent-events: bad response: %w", err)
	}
	return res, nil
}

// Heartbeat is what the agent reports every few seconds.
type Heartbeat struct {
	Version   string    `json:"version"`
	Hostname  string    `json:"hostname"`
	StartedAt time.Time `json:"started_at"`
	// ConfigVersion is the version the agent is running.
	ConfigVersion string `json:"config_version"`
	// ConfigSource is "control_plane" or "cache".
	ConfigSource  string `json:"config_source"`
	QueuedEvents  int    `json:"queued_events"`
	DroppedEvents uint64 `json:"dropped_events"`
	Feeds         []any  `json:"feeds"`
}

// HeartbeatReply is the agent-heartbeat response.
type HeartbeatReply struct {
	ServerTime    time.Time `json:"server_time"`
	ConfigVersion string    `json:"config_version"`
}

// SendHeartbeat posts a heartbeat.
func (c *Client) SendHeartbeat(ctx context.Context, hb Heartbeat) (HeartbeatReply, error) {
	var r HeartbeatReply
	_, data, err := c.do(ctx, http.MethodPost, "agent-heartbeat", hb, nil)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return r, fmt.Errorf("agent-heartbeat: bad response: %w", err)
	}
	return r, nil
}
