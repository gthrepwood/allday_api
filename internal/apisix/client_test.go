package apisix

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSyncUpstream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("method = %q, want PUT", r.Method)
		}
		if r.URL.Path != "/apisix/admin/upstreams/go-time-upstream" {
			t.Errorf("path = %q, want /apisix/admin/upstreams/go-time-upstream", r.URL.Path)
		}
		if r.Header.Get("X-API-KEY") != "test-key" {
			t.Errorf("X-API-KEY = %q, want test-key", r.Header.Get("X-API-KEY"))
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", r.Header.Get("Content-Type"))
		}

		var upstream upstreamPayload
		if err := json.NewDecoder(r.Body).Decode(&upstream); err != nil {
			t.Errorf("decode request body: %v", err)
			return
		}
		if upstream.Name != "go-time-upstream" || upstream.Type != "roundrobin" {
			t.Errorf("unexpected upstream: %+v", upstream)
		}
		if upstream.Nodes["127.0.0.1:8080"] != 1 {
			t.Errorf("unexpected upstream nodes: %+v", upstream.Nodes)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := Client{
		AdminURL:   server.URL + "/apisix/admin",
		APIKey:     "test-key",
		Upstream:   "http://127.0.0.1:8080",
		UpstreamID: "go-time-upstream",
		HTTPClient: server.Client(),
	}
	if err := client.SyncUpstream(context.Background()); err != nil {
		t.Fatalf("SyncUpstream() error = %v", err)
	}
}

func TestSyncRouteReferencesUpstream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("method = %q, want PUT", r.Method)
		}
		if r.URL.Path != "/apisix/admin/routes/1" {
			t.Errorf("path = %q, want /apisix/admin/routes/1", r.URL.Path)
		}
		if r.Header.Get("X-API-KEY") != "test-key" {
			t.Errorf("X-API-KEY = %q, want test-key", r.Header.Get("X-API-KEY"))
		}

		var route routePayload
		if err := json.NewDecoder(r.Body).Decode(&route); err != nil {
			t.Errorf("decode request body: %v", err)
			return
		}
		if route.Name != "go-time" || route.URI != "/time" || route.UpstreamID != "go-time-upstream" {
			t.Errorf("unexpected route: %+v", route)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := Client{
		AdminURL:   server.URL + "/apisix/admin",
		APIKey:     "test-key",
		UpstreamID: "go-time-upstream",
		HTTPClient: server.Client(),
	}
	if err := client.SyncRoute(context.Background(), Route{ID: "1", Name: "go-time", URI: "/time"}); err != nil {
		t.Fatalf("SyncRoute() error = %v", err)
	}
}

func TestSyncRouteFailures(t *testing.T) {
	tests := []struct {
		name   string
		client Client
		route  Route
	}{
		{
			name:   "missing route ID",
			client: Client{APIKey: "key", UpstreamID: "upstream"},
			route:  Route{Name: "route", URI: "/"},
		},
		{
			name:   "missing API key",
			client: Client{UpstreamID: "upstream"},
			route:  Route{ID: "1", Name: "route", URI: "/"},
		},
		{
			name:   "missing upstream ID",
			client: Client{APIKey: "key"},
			route:  Route{ID: "1", Name: "route", URI: "/"},
		},
		{
			name:   "invalid admin URL",
			client: Client{AdminURL: "://invalid", APIKey: "key", UpstreamID: "upstream"},
			route:  Route{ID: "1", Name: "route", URI: "/"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.client.SyncRoute(context.Background(), test.route); err == nil {
				t.Fatal("SyncRoute() succeeded, want error")
			}
		})
	}

	failureServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "route rejected", http.StatusBadRequest)
	}))
	defer failureServer.Close()
	client := Client{
		AdminURL:   failureServer.URL,
		APIKey:     "key",
		UpstreamID: "upstream",
		HTTPClient: failureServer.Client(),
	}
	err := client.SyncRoute(context.Background(), Route{ID: "1", Name: "route", URI: "/"})
	if err == nil || !strings.Contains(err.Error(), "400 Bad Request") || !strings.Contains(err.Error(), "route rejected") {
		t.Fatalf("SyncRoute() error = %v, want APISIX response details", err)
	}

	closedServer := httptest.NewServer(http.NotFoundHandler())
	closedURL := closedServer.URL
	closedServer.Close()
	client.AdminURL = closedURL
	if err := client.SyncRoute(context.Background(), Route{ID: "1", Name: "route", URI: "/"}); err == nil {
		t.Fatal("SyncRoute() with unreachable Admin API succeeded")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client.AdminURL = failureServer.URL
	if err := client.SyncRoute(ctx, Route{ID: "1", Name: "route", URI: "/"}); err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("SyncRoute() canceled error = %v, want context.Canceled", err)
	}
}

func TestSyncUpstreamFailures(t *testing.T) {
	tests := []struct {
		name   string
		client Client
	}{
		{
			name:   "missing API key",
			client: Client{Upstream: "localhost:8080", UpstreamID: "upstream"},
		},
		{
			name:   "missing upstream ID",
			client: Client{APIKey: "key", Upstream: "localhost:8080"},
		},
		{
			name:   "invalid upstream address",
			client: Client{AdminURL: "http://localhost:9180/apisix/admin", APIKey: "key", Upstream: "ftp://localhost:21", UpstreamID: "upstream"},
		},
		{
			name:   "invalid admin URL",
			client: Client{AdminURL: "://invalid", APIKey: "key", Upstream: "localhost:8080", UpstreamID: "upstream"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.client.SyncUpstream(context.Background()); err == nil {
				t.Fatal("SyncUpstream() succeeded, want error")
			}
		})
	}
}
