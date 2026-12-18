package apisix

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Route struct {
	ID   string
	Name string
	URI  string

	// EnableWebSocket enables WebSocket proxying on this route.
	EnableWebSocket bool
}

type Client struct {
	AdminURL   string
	APIKey     string
	Upstream   string
	UpstreamID string
	HTTPClient *http.Client
}

type routePayload struct {
	Name           string `json:"name"`
	URI            string `json:"uri"`
	UpstreamID     string `json:"upstream_id"`
	EnableWebsocket bool `json:"enable_websocket,omitempty"`
}

type upstreamPayload struct {
	Name  string         `json:"name"`
	Type  string         `json:"type"`
	Nodes map[string]int `json:"nodes"`
}

func (c Client) SyncUpstream(ctx context.Context) error {
	if c.APIKey == "" {
		return fmt.Errorf("APISIX_API_KEY must not be empty")
	}
	if c.UpstreamID == "" {
		return fmt.Errorf("APISIX upstream ID must not be empty")
	}

	node, err := parseUpstreamNode(c.Upstream)
	if err != nil {
		return err
	}
	payload := upstreamPayload{
		Name:  c.UpstreamID,
		Type:  "roundrobin",
		Nodes: map[string]int{node: 1},
	}
	return c.putResource(ctx, "upstreams", c.UpstreamID, "upstream", "", payload)
}

func (c Client) SyncRoute(ctx context.Context, route Route) error {
	if route.ID == "" {
		return fmt.Errorf("APISIX route ID must not be empty")
	}
	if c.APIKey == "" {
		return fmt.Errorf("APISIX_API_KEY must not be empty")
	}
	if c.UpstreamID == "" {
		return fmt.Errorf("APISIX upstream ID must not be empty")
	}

	payload := routePayload{Name: route.Name, URI: route.URI, UpstreamID: c.UpstreamID, EnableWebsocket: route.EnableWebSocket}
	fullURL, err := url.JoinPath(c.Upstream, route.URI)
	if err != nil {
		return fmt.Errorf("build route URL: %w", err)
	}
	return c.putResource(ctx, "routes", route.ID, "route", fullURL, payload)
}

func (c Client) putResource(ctx context.Context, resource, id, label, detail string, payload any) error {
	target, err := url.JoinPath(c.AdminURL, resource, url.PathEscape(id))
	if err != nil {
		return fmt.Errorf("build APISIX %s URL: %w", label, err)
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode APISIX %s: %w", label, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create APISIX %s request: %w", label, err)
	}
	req.Header.Set("X-API-KEY", c.APIKey)
	req.Header.Set("Content-Type", "application/json")

	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("sync APISIX %s: %w", label, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		details, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("APISIX %s sync failed: %s: %s", label, resp.Status, strings.TrimSpace(string(details)))
	}

	if detail != "" {
		log.Printf("Synchronized APISIX %s %s %s", label, id, detail)
	} else {
		log.Printf("Synchronized APISIX %s %s", label, id)
	}
	return nil
}
