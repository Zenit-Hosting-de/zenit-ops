package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

// DaemonHealth represents the JSON payload from GET /api/health.
type DaemonHealth struct {
	Status  string `json:"status"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// DaemonClient communicates with a running local Zenit Ops daemon using
// metadata auto-discovery and Bearer token authentication from <dataDir>/.access_token.
type DaemonClient struct {
	BaseURL      string
	Token        string
	DataDir      string
	HTTPClient   *http.Client
	StreamClient *http.Client
}

// DiscoverDaemonPort returns the active daemon port from daemon.json or the default 3333.
func DiscoverDaemonPort(dataDir string) int {
	if meta, err := daemon.ReadMetadata(dataDir); err == nil && meta.Port > 0 {
		return meta.Port
	}
	return defaultDaemonPort
}

// DiscoverDaemonURL resolves the running daemon base URL from ZENIT_OPS_URL or daemon.json,
// falling back to http://127.0.0.1:3333.
func DiscoverDaemonURL(dataDir string) string {
	if envURL := strings.TrimSpace(os.Getenv("ZENIT_OPS_URL")); envURL != "" {
		return strings.TrimRight(envURL, "/")
	}
	host := "127.0.0.1"
	port := defaultDaemonPort
	if meta, err := daemon.ReadMetadata(dataDir); err == nil {
		if meta.Port > 0 {
			port = meta.Port
		}
		if h := strings.TrimSpace(meta.Host); h != "" && h != "0.0.0.0" && h != "::" && h != "[::]" {
			host = h
		}
	}
	return fmt.Sprintf("http://%s:%d", host, port)
}

// ReadAccessToken loads the access token from ZENIT_OPS_TOKEN or <dataDir>/.access_token.
func ReadAccessToken(dataDir string) string {
	if envTok := strings.TrimSpace(os.Getenv("ZENIT_OPS_TOKEN")); envTok != "" {
		return envTok
	}
	if strings.TrimSpace(dataDir) == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, ".access_token"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// NewDaemonClient creates a DaemonClient auto-discovered from dataDir.
func NewDaemonClient(dataDir string) *DaemonClient {
	return NewDaemonClientWithURL(DiscoverDaemonURL(dataDir), dataDir)
}

// NewDaemonClientWithURL creates a DaemonClient targeting an explicit baseURL while reading token auth from dataDir.
func NewDaemonClientWithURL(baseURL, dataDir string) *DaemonClient {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = DiscoverDaemonURL(dataDir)
	}
	streamTransport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   3 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ResponseHeaderTimeout: 10 * time.Second,
	}
	return &DaemonClient{
		BaseURL: base,
		Token:   ReadAccessToken(dataDir),
		DataDir: dataDir,
		HTTPClient: &http.Client{
			Timeout: 4 * time.Second,
		},
		StreamClient: &http.Client{
			Transport: streamTransport,
		},
	}
}

// NewRequest creates an authenticated HTTP request against the daemon API.
func (c *DaemonClient) NewRequest(ctx context.Context, method, endpoint string, body io.Reader) (*http.Request, error) {
	if !strings.HasPrefix(endpoint, "/") {
		endpoint = "/" + endpoint
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+endpoint, body)
	if err != nil {
		return nil, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	return req, nil
}

// GetJSON performs an authenticated GET request and decodes the JSON response body into dst.
func (c *DaemonClient) GetJSON(ctx context.Context, endpoint string, dst any) error {
	req, err := c.NewRequest(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")

	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 4 * time.Second}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		msg := strings.TrimSpace(string(raw))
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("daemon API %s returned HTTP %d: %s", endpoint, resp.StatusCode, msg)
	}
	if dst == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

// Health probes GET /api/health to check whether the daemon is reachable.
func (c *DaemonClient) Health(ctx context.Context) (DaemonHealth, error) {
	var h DaemonHealth
	err := c.GetJSON(ctx, "/api/health", &h)
	return h, err
}

// TelemetrySummary fetches daily/weekly token & cost metrics from GET /api/telemetry/summary.
func (c *DaemonClient) TelemetrySummary(ctx context.Context) (*telemetry.UsageSummary, error) {
	var summary telemetry.UsageSummary
	if err := c.GetJSON(ctx, "/api/telemetry/summary", &summary); err != nil {
		return nil, err
	}
	return &summary, nil
}

// ListPipelineRuns fetches pipeline runs for workspaceID from GET /api/workspaces/{id}/pipeline/runs.
func (c *DaemonClient) ListPipelineRuns(ctx context.Context, workspaceID string) ([]pipeline.PipelineRun, error) {
	var payload struct {
		Runs []pipeline.PipelineRun `json:"runs"`
	}
	endpoint := fmt.Sprintf("/api/workspaces/%s/pipeline/runs", url.PathEscape(workspaceID))
	if err := c.GetJSON(ctx, endpoint, &payload); err != nil {
		return nil, err
	}
	return payload.Runs, nil
}

// StreamEvents subscribes to GET /api/events/stream over SSE, applies optional server+client filtering,
// and invokes onEvent for each matching bus.Event until ctx is canceled or the stream closes.
func (c *DaemonClient) StreamEvents(ctx context.Context, workspaceID string, filter bus.EventFilter, onEvent func(bus.Event) error) error {
	params := url.Values{}
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" {
		wsID = strings.TrimSpace(filter.WorkspaceID)
	}
	if wsID != "" {
		params.Set("workspaceId", wsID)
	}
	if runID := strings.TrimSpace(filter.RunID); runID != "" {
		params.Set("runId", runID)
	}
	if layerID := strings.TrimSpace(filter.LayerID); layerID != "" {
		params.Set("layerId", layerID)
	}
	if agent := strings.TrimSpace(filter.AgentName); agent != "" {
		params.Set("agentName", agent)
	}
	if len(filter.Types) > 0 {
		types := make([]string, 0, len(filter.Types))
		for _, t := range filter.Types {
			if s := strings.TrimSpace(string(t)); s != "" {
				types = append(types, s)
			}
		}
		if len(types) > 0 {
			params.Set("types", strings.Join(types, ","))
		}
	}
	if len(filter.ExcludeTypes) > 0 {
		ex := make([]string, 0, len(filter.ExcludeTypes))
		for _, t := range filter.ExcludeTypes {
			if s := strings.TrimSpace(string(t)); s != "" {
				ex = append(ex, s)
			}
		}
		if len(ex) > 0 {
			params.Set("excludeTypes", strings.Join(ex, ","))
		}
	}

	endpoint := "/api/events/stream"
	if encoded := params.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}

	req, err := c.NewRequest(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")

	streamClient := c.StreamClient
	if streamClient == nil {
		streamClient = &http.Client{}
	}
	resp, err := streamClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		msg := strings.TrimSpace(string(raw))
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("SSE stream returned HTTP %d: %s", resp.StatusCode, msg)
	}

	effectiveFilter := filter
	if wsID != "" && strings.TrimSpace(effectiveFilter.WorkspaceID) == "" {
		effectiveFilter.WorkspaceID = wsID
	}

	dispatch := func(dataLines []string) error {
		if len(dataLines) == 0 {
			return nil
		}
		payload := strings.TrimSpace(strings.Join(dataLines, "\n"))
		if payload == "" {
			return nil
		}
		var ev bus.Event
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			return nil
		}
		if !bus.MatchesFilter(ev, effectiveFilter) {
			return nil
		}
		if onEvent != nil {
			return onEvent(ev)
		}
		return nil
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)

	var dataLines []string
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if err := dispatch(dataLines); err != nil {
				return err
			}
			dataLines = dataLines[:0]
			continue
		}
		if strings.HasPrefix(line, ":") {
			// SSE keepalive/comment frame
			continue
		}
		if strings.HasPrefix(line, "data:") {
			val := strings.TrimPrefix(line, "data:")
			val = strings.TrimPrefix(val, " ")
			dataLines = append(dataLines, val)
		}
	}
	if len(dataLines) > 0 {
		if err := dispatch(dataLines); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
	return nil
}
