package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"api_collection/internal/apisix"
	"golang.org/x/crypto/bcrypt"
)

func TestRunWithConfigStartsAndStopsApplication(t *testing.T) {
	tempDir := t.TempDir()
	loginFile := filepath.Join(tempDir, "logins.json")
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	loginData := fmt.Sprintf("{\"users\":{\"alice\":\"%s\"}}", passwordHash)
	if err := os.WriteFile(loginFile, []byte(loginData), 0600); err != nil {
		t.Fatal(err)
	}

	routes := []apisix.Route{
		{ID: "time", Name: "time", URI: "/time"},
		{ID: "login", Name: "login", URI: "/login"},
		{ID: "whoami", Name: "whoami", URI: "/whoami"},
		{ID: "newuser", Name: "newuser", URI: "/newuser"},
		{ID: "go-time-addkey", Name: "go-time-addkey", URI: "/addkey"},
		{ID: "go-time-delete", Name: "go-time-delete", URI: "/delete"},
		{ID: "go-time-update", Name: "go-time-update", URI: "/update"},
		{ID: "go-time-get", Name: "go-time-get", URI: "/get"},
		{ID: "go-time-getdatastore", Name: "go-time-getdatastore", URI: "/getdatastore"},
		{ID: "go-time-setupdatastore", Name: "go-time-setupdatastore", URI: "/setupdatastore"},
		{ID: "go-time-keysindatastore", Name: "go-time-keysindatastore", URI: "/keysindatastore"},
		{ID: "go-time-getdatastorews", Name: "go-time-getdatastorews", URI: "/getdatastorews"},
		{ID: "go-time-refresh", Name: "go-time-refresh", URI: "/refresh"},
		{ID: "go-time-access", Name: "go-time-access", URI: "/datastore/access"},
	}
	var expectedUpstreamNode string
	syncedPaths := make(chan string, len(routes)+1)
	adminServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("APISIX method = %q, want PUT", r.Method)
		}
		if r.Header.Get("X-API-KEY") != "test-key" {
			t.Errorf("APISIX key header = %q, want test-key", r.Header.Get("X-API-KEY"))
		}
		switch r.URL.Path {
		case "/upstreams/go-time-upstream":
			var upstream struct {
				Name  string         `json:"name"`
				Nodes map[string]int `json:"nodes"`
			}
			if err := json.NewDecoder(r.Body).Decode(&upstream); err != nil {
				t.Errorf("decode APISIX upstream: %v", err)
			} else if upstream.Name != "go-time-upstream" {
				t.Errorf("upstream name = %q, want go-time-upstream", upstream.Name)
			} else if upstream.Nodes[expectedUpstreamNode] != 1 {
				t.Errorf("upstream nodes = %+v, want %s", upstream.Nodes, expectedUpstreamNode)
			}
		default:
			var route struct {
				UpstreamID string `json:"upstream_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&route); err != nil {
				t.Errorf("decode APISIX route: %v", err)
			} else if route.UpstreamID != "go-time-upstream" {
				t.Errorf("route upstream ID = %q, want go-time-upstream", route.UpstreamID)
			}
		}
		syncedPaths <- r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer adminServer.Close()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listenAddr := listener.Addr().String()
	expectedUpstreamNode = listenAddr
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	cfg := config{
		listenAddr:   listenAddr,
		apiKey:       "test-key",
		adminToken:   "local-admin-token",
		adminURL:     adminServer.URL,
		upstream:     "",
		upstreamID:   "go-time-upstream",
		loginFile:    loginFile,
		tokenDir:     filepath.Join(tempDir, "access_tokens"),
		datastoreDir: filepath.Join(tempDir, "datastores"),
		routes:       routes,
	}
	go func() {
		done <- runWithConfig(ctx, cfg)
	}()

	expectedPaths := map[string]bool{
		"/upstreams/go-time-upstream":     false,
		"/routes/time":                    false,
		"/routes/login":                   false,
		"/routes/whoami":                  false,
		"/routes/newuser":                 false,
		"/routes/go-time-addkey":          false,
		"/routes/go-time-delete":          false,
		"/routes/go-time-update":          false,
		"/routes/go-time-get":             false,
		"/routes/go-time-getdatastore":    false,
		"/routes/go-time-setupdatastore":  false,
		"/routes/go-time-keysindatastore": false,
		"/routes/go-time-getdatastorews":  false,
		"/routes/go-time-refresh":         false,
		"/routes/go-time-access":          false,
	}
	for i := range len(routes) + 1 {
		select {
		case path := <-syncedPaths:
			if i == 0 && path != "/upstreams/go-time-upstream" {
				t.Errorf("first APISIX resource = %q, want upstream registration", path)
			}
			if _, ok := expectedPaths[path]; !ok {
				t.Errorf("unexpected synchronized route path %q", path)
			}
			expectedPaths[path] = true
		case err := <-done:
			t.Fatalf("runWithConfig() exited before syncing routes: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for APISIX routes to synchronize")
		}
	}
	for path, synced := range expectedPaths {
		if !synced {
			t.Errorf("route %s was not synchronized", path)
		}
	}

	client := &http.Client{Timeout: time.Second}
	var loginBody struct {
		AccessToken string `json:"AccesToken"`
	}
	waitUntil := time.Now().Add(5 * time.Second)
	for {
		req, err := http.NewRequest(http.MethodPost, "http://"+listenAddr+"/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err == nil {
			if resp.StatusCode != http.StatusOK {
				_ = resp.Body.Close()
				t.Fatalf("POST /login status = %d, want 200", resp.StatusCode)
			}
			if err := json.NewDecoder(resp.Body).Decode(&loginBody); err != nil {
				_ = resp.Body.Close()
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			break
		}
		if time.Now().After(waitUntil) {
			t.Fatalf("server did not start: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if loginBody.AccessToken == "" {
		t.Fatal("POST /login returned an empty token")
	}

	newUserReq, err := http.NewRequest(http.MethodPost, "http://"+listenAddr+"/newuser",
		strings.NewReader(`{"token":"local-admin-token","username":"bob","password":"new-secret"}`))
	if err != nil {
		t.Fatal(err)
	}
	newUserReq.Header.Set("Content-Type", "application/json")
	newUserResp, err := client.Do(newUserReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = newUserResp.Body.Close()
	if newUserResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /newuser status = %d, want 201", newUserResp.StatusCode)
	}

	whoamiReq, err := http.NewRequest(http.MethodGet, "http://"+listenAddr+"/whoami", nil)
	if err != nil {
		t.Fatal(err)
	}
	whoamiReq.Header.Set("Authorization", "Bearer "+loginBody.AccessToken)
	whoamiResp, err := client.Do(whoamiReq)
	if err != nil {
		t.Fatal(err)
	}
	var whoamiBody struct {
		LoginName string `json:"loginname"`
	}
	if err := json.NewDecoder(whoamiResp.Body).Decode(&whoamiBody); err != nil {
		_ = whoamiResp.Body.Close()
		t.Fatal(err)
	}
	_ = whoamiResp.Body.Close()
	if whoamiResp.StatusCode != http.StatusOK || whoamiBody.LoginName != "alice" {
		t.Fatalf("GET /whoami = status %d, loginname %q", whoamiResp.StatusCode, whoamiBody.LoginName)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runWithConfig() error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runWithConfig() did not shut down after context cancellation")
	}
}

func TestRunWithConfigReturnsAPISIXError(t *testing.T) {
	tempDir := t.TempDir()
	loginFile := filepath.Join(tempDir, "logins.json")
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	loginData := fmt.Sprintf("{\"users\":{\"alice\":\"%s\"}}", passwordHash)
	if err := os.WriteFile(loginFile, []byte(loginData), 0600); err != nil {
		t.Fatal(err)
	}
	adminServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "sync failed", http.StatusBadRequest)
	}))
	defer adminServer.Close()

	err = runWithConfig(context.Background(), config{
		listenAddr: "127.0.0.1:0",
		apiKey:     "test-key",
		adminURL:   adminServer.URL,
		upstream:   "http://127.0.0.1:8080",
		upstreamID: "test-upstream",
		loginFile:  loginFile,
		tokenDir:   filepath.Join(tempDir, "tokens"),
		routes:     []apisix.Route{{ID: "time", Name: "time", URI: "/time"}},
	})
	if err == nil {
		t.Fatal("runWithConfig() succeeded after APISIX rejected the route")
	}
}

func TestDiscoverUpstreamAddressUsesLocalInterfaceAndListenerPort(t *testing.T) {
	addr, err := discoverUpstreamAddress(
		"http://127.0.0.1:9180/apisix/admin",
		&net.TCPAddr{IP: net.IPv4zero, Port: 8080},
	)
	if err != nil {
		t.Fatal(err)
	}
	if addr != "http://127.0.0.1:8080" {
		t.Fatalf("discoverUpstreamAddress() = %q, want http://127.0.0.1:8080", addr)
	}
}

func TestRunWithConfigReturnsLoginPathError(t *testing.T) {
	tempDir := t.TempDir()
	blockingFile := filepath.Join(tempDir, "data")
	if err := os.WriteFile(blockingFile, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	err := runWithConfig(context.Background(), config{
		listenAddr: "127.0.0.1:0",
		loginFile:  filepath.Join(blockingFile, "logins"),
		tokenDir:   filepath.Join(tempDir, "tokens"),
	})
	if err == nil {
		t.Fatal("runWithConfig() succeeded with an uncreatable login file path")
	}
}

func TestRunWithConfigReturnsListenError(t *testing.T) {
	tempDir := t.TempDir()
	loginFile := filepath.Join(tempDir, "logins.json")
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	loginData := fmt.Sprintf("{\"users\":{\"alice\":\"%s\"}}", passwordHash)
	if err := os.WriteFile(loginFile, []byte(loginData), 0600); err != nil {
		t.Fatal(err)
	}
	err = runWithConfig(context.Background(), config{
		listenAddr: "invalid-listen-address",
		loginFile:  loginFile,
		tokenDir:   filepath.Join(tempDir, "tokens"),
	})
	if err == nil {
		t.Fatal("runWithConfig() succeeded with an invalid listen address")
	}
}
