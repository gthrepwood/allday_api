package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfigDefaultsAndOverrides(t *testing.T) {
	for _, name := range []string{
		"APISIX_ADMIN_URL",
		"LISTEN_ADDR",
		"SETTINGS_FILE",
		"APISIX_UPSTREAM_ADDR",
		"APISIX_UPSTREAM_ID",
		"APISIX_ROUTE_ID",
		"APISIX_DOCS_ROUTE_ID",
		"APISIX_OPENAPI_ROUTE_ID",
		"APISIX_LOGIN_ROUTE_ID",
		"APISIX_WHOAMI_ROUTE_ID",
		"APISIX_ADDKEY_ROUTE_ID",
		"APISIX_DELETE_ROUTE_ID",
		"APISIX_GET_ROUTE_ID",
		"APISIX_GETDATASTORE_ROUTE_ID",
		"APISIX_SETUP_DATASTORE_ROUTE_ID",
		"APISIX_KEYS_IN_DATASTORE_ROUTE_ID",
		"APISIX_GETDEFAULTS_ROUTE_ID",
	} {
		t.Setenv(name, "")
	}
	t.Setenv("SECRETS_FILE", filepath.Join(t.TempDir(), "secrets.json"))
	t.Setenv("SETTINGS_FILE", filepath.Join(t.TempDir(), "missing-settings.json"))
	t.Setenv("APISIX_API_KEY", "test-key")

	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.listenAddr != ":8080" || cfg.apiKey != "test-key" ||
		cfg.adminURL != "http://192.168.100.227:9180/apisix/admin" ||
		cfg.upstream != "" {
		t.Fatalf("unexpected server config: %+v", cfg)
	}
	if cfg.adminToken == "" {
		t.Fatal("loadConfig() returned an empty local admin token")
	}
	if cfg.upstreamID != "go-time-upstream" {
		t.Fatalf("default upstream ID = %q, want go-time-upstream", cfg.upstreamID)
	}
	if cfg.loginFile != "./data/logins.json" || cfg.tokenDir != "./data/runtime/access_tokens" {
		t.Fatalf("auth paths = %q, %q", cfg.loginFile, cfg.tokenDir)
	}
	if len(cfg.routes) != 17 {
		t.Fatalf("route count = %d, want 17", len(cfg.routes))
	}
	if cfg.routes[0].ID != "time" || cfg.routes[0].URI != "/time" ||
		cfg.routes[3].ID != "go-time-login" || cfg.routes[3].URI != "/login" ||
		cfg.routes[4].ID != "go-time-whoami" || cfg.routes[4].URI != "/whoami" ||
		cfg.routes[5].ID != "go-time-newuser" || cfg.routes[5].URI != "/newuser" ||
		cfg.routes[6].ID != "go-time-addkey" || cfg.routes[6].URI != "/addkey" ||
		cfg.routes[7].ID != "go-time-delete" || cfg.routes[7].URI != "/delete" ||
		cfg.routes[8].ID != "go-time-update" || cfg.routes[8].URI != "/update" ||
		cfg.routes[9].ID != "go-time-get" || cfg.routes[9].URI != "/get" ||
		cfg.routes[10].ID != "go-time-getdatastore" || cfg.routes[10].URI != "/getdatastore" ||
		cfg.routes[11].ID != "go-time-setupdatastore" || cfg.routes[11].URI != "/setupdatastore" ||
		cfg.routes[12].ID != "go-time-keysindatastore" || cfg.routes[12].URI != "/keysindatastore" ||
		cfg.routes[13].ID != "go-time-getdatastorews" || cfg.routes[13].URI != "/getdatastorews" ||
		cfg.routes[14].ID != "go-time-getdefaults" || cfg.routes[14].URI != "/getdefaults" ||
		cfg.routes[15].ID != "go-time-refresh" || cfg.routes[15].URI != "/refresh" ||
		cfg.routes[16].ID != "go-time-access" || cfg.routes[16].URI != "/datastore/access" {
		t.Fatalf("unexpected default routes: %+v", cfg.routes)
	}

	t.Setenv("APISIX_ADMIN_URL", "http://admin.example/apisix/admin")
	t.Setenv("LISTEN_ADDR", ":9090")
	t.Setenv("APISIX_UPSTREAM_ADDR", "http://api.example:9000")
	t.Setenv("APISIX_UPSTREAM_ID", "api-upstream")
	t.Setenv("APISIX_ROUTE_ID", "time-route")
	t.Setenv("APISIX_DOCS_ROUTE_ID", "docs-route")
	t.Setenv("APISIX_OPENAPI_ROUTE_ID", "spec-route")
	t.Setenv("APISIX_LOGIN_ROUTE_ID", "login-route")
	t.Setenv("APISIX_WHOAMI_ROUTE_ID", "whoami-route")
	t.Setenv("APISIX_NEWUSER_ROUTE_ID", "newuser-route")
	t.Setenv("APISIX_GETDEFAULTS_ROUTE_ID", "defaults-route")
	cfg, err = loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.listenAddr != ":9090" || cfg.adminURL != "http://admin.example/apisix/admin" ||
		cfg.upstream != "http://api.example:9000" || cfg.upstreamID != "api-upstream" {
		t.Fatalf("APISIX URLs were not overridden: %+v", cfg)
	}
	for i, id := range []string{"time-route", "docs-route", "spec-route", "login-route", "whoami-route", "newuser-route"} {
		if cfg.routes[i].ID != id {
			t.Errorf("route %d ID = %q, want %q", i, cfg.routes[i].ID, id)
		}
		if cfg.routes[14].ID != "defaults-route" {
			t.Errorf("GET defaults route ID = %q, want defaults-route", cfg.routes[14].ID)
		}
	}
}

func TestEnvOrDefault(t *testing.T) {
	t.Setenv("TEST_CONFIG_VALUE", "")
	if got := envOrDefault("TEST_CONFIG_VALUE", "fallback"); got != "fallback" {
		t.Fatalf("envOrDefault() = %q, want fallback", got)
	}
	t.Setenv("TEST_CONFIG_VALUE", " configured ")
	if got := envOrDefault("TEST_CONFIG_VALUE", "fallback"); got != "configured" {
		t.Fatalf("envOrDefault() = %q, want configured", got)
	}
}

func TestLoadConfigUsesSettingsPort(t *testing.T) {
	settingsFile := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(settingsFile, []byte(`{
		"port": 9090,
		"admin_url": "http://admin.example/apisix/admin",
		"upstream_addr": "http://api.example:9000",
		"upstream_id": "api-upstream"
	}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SETTINGS_FILE", settingsFile)
	t.Setenv("LISTEN_ADDR", "")
	t.Setenv("SECRETS_FILE", filepath.Join(t.TempDir(), "secrets.json"))
	t.Setenv("APISIX_API_KEY", "test-key")

	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.listenAddr != ":9090" || cfg.adminURL != "http://admin.example/apisix/admin" ||
		cfg.upstream != "http://api.example:9000" || cfg.upstreamID != "api-upstream" {
		t.Fatalf("settings were not loaded: %+v", cfg)
	}
}

func TestRunReturnsConfigurationError(t *testing.T) {
	setWorkingDirectory(t, t.TempDir())
	t.Setenv("APISIX_API_KEY", "")
	t.Setenv("SECRETS_FILE", "./data/secrets.json")
	if err := run(context.Background()); err == nil {
		t.Fatal("run() succeeded without an API key")
	}
}

func setWorkingDirectory(t *testing.T, dir string) {
	t.Helper()
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(oldDir); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})
}
