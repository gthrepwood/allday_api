package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"api_collection/internal/apisix"
	"api_collection/internal/secrets"
)

type config struct {
	listenAddr      string
	apiKey          string
	adminToken      string
	adminURL        string
	upstream        string
	upstreamID      string
	loginFile       string
	tokenDir        string
	datastoreDir    string
	datastoreDB     string
	logRequests     bool
	logResponse     bool
	settingsFile    string
	webURL          string
	googleClientID  string
	routes          []apisix.Route
}

func loadConfig() (config, error) {
	secretsFile := envOrDefault("SECRETS_FILE", "./data/secrets.json")
	secretValues, err := secrets.Load(
		secretsFile,
		"./secrets.txt",
		os.Getenv("APISIX_API_KEY"),
		os.Getenv("ALLDAY_ADMIN_TOKEN"),
	)
	if err != nil {
		return config{}, err
	}

	settingsFile := envOrDefault("SETTINGS_FILE", "./data/settings.json")
	settings, err := loadSettings(settingsFile)
	if err != nil {
		return config{}, err
	}

	return config{
		listenAddr:      envOrDefault("LISTEN_ADDR", fmt.Sprintf(":%d", settings.Port)),
		apiKey:          secretValues.AdminKey,
		adminToken:      secretValues.AdminToken,
		adminURL:        envOrDefault("APISIX_ADMIN_URL", settings.AdminURL),
		upstream:        envOrDefault("APISIX_UPSTREAM_ADDR", settings.UpstreamAddr),
		upstreamID:      envOrDefault("APISIX_UPSTREAM_ID", settings.UpstreamID),
		loginFile:       "./data/logins.json",
		tokenDir:        "./data/runtime/access_tokens",
		datastoreDir:    envOrDefault("DATASTORE_DIR", "./data/runtime/datastores"),
		datastoreDB:     envOrDefault("DATASTORE_DB", "./data/runtime/datastore.db"),
		logRequests:     envOrDefaultBool("APISIX_DATASTORE_LOG_REQUESTS", settings.LogRequests),
		logResponse:     envOrDefaultBool("APISIX_DATASTORE_LOG_RESPONSE", settings.LogResponse),
		settingsFile:    settingsFile,
		webURL:          envOrDefault("APISIX_WEB_URL", settings.Web),
		googleClientID:  envOrDefault("GOOGLE_CLIENT_ID", settings.GoogleClientID),
		routes: []apisix.Route{
			{ID: envOrDefault("APISIX_ROUTE_ID", "time"), Name: "go-time", URI: "/time"},
			{ID: envOrDefault("APISIX_DOCS_ROUTE_ID", "go-time-docs"), Name: "go-time-docs", URI: "/docs"},
			{ID: envOrDefault("APISIX_OPENAPI_ROUTE_ID", "go-time-openapi"), Name: "go-time-openapi", URI: "/openapi.json"},
			{ID: envOrDefault("APISIX_LOGIN_ROUTE_ID", "go-time-login"), Name: "go-time-login", URI: "/login"},
			{ID: envOrDefault("APISIX_WHOAMI_ROUTE_ID", "go-time-whoami"), Name: "go-time-whoami", URI: "/whoami"},
			{ID: envOrDefault("APISIX_NEWUSER_ROUTE_ID", "go-time-newuser"), Name: "go-time-newuser", URI: "/newuser"},
			{ID: envOrDefault("APISIX_ADDKEY_ROUTE_ID", "go-time-addkey"), Name: "go-time-addkey", URI: "/addkey"},
			{ID: envOrDefault("APISIX_DELETE_ROUTE_ID", "go-time-delete"), Name: "go-time-delete", URI: "/delete"},
			{ID: envOrDefault("APISIX_UPDATE_ROUTE_ID", "go-time-update"), Name: "go-time-update", URI: "/update"},
			{ID: envOrDefault("APISIX_GET_ROUTE_ID", "go-time-get"), Name: "go-time-get", URI: "/get"},
			{ID: envOrDefault("APISIX_GETDATASTORE_ROUTE_ID", "go-time-getdatastore"), Name: "go-time-getdatastore", URI: "/getdatastore"},
			{ID: envOrDefault("APISIX_SETUP_DATASTORE_ROUTE_ID", "go-time-setupdatastore"), Name: "go-time-setupdatastore", URI: "/setupdatastore"},
			{ID: envOrDefault("APISIX_KEYS_IN_DATASTORE_ROUTE_ID", "go-time-keysindatastore"), Name: "go-time-keysindatastore", URI: "/keysindatastore"},
			{ID: envOrDefault("APISIX_GET_DATASTORE_WS_ROUTE_ID", "go-time-getdatastorews"), Name: "go-time-getdatastorews", URI: "/getdatastorews", EnableWebSocket: true},
			{ID: envOrDefault("APISIX_GETDEFAULTS_ROUTE_ID", "go-time-getdefaults"), Name: "go-time-getdefaults", URI: "/getdefaults"},
			{ID: envOrDefault("APISIX_REFRESH_ROUTE_ID", "go-time-refresh"), Name: "go-time-refresh", URI: "/refresh"},
			{ID: envOrDefault("APISIX_ACCESS_ROUTE_ID", "go-time-access"), Name: "go-time-access", URI: "/datastore/access"},
		},
	}, nil
}

type settings struct {
	Port           int    `json:"port"`
	AdminURL       string `json:"admin_url"`
	UpstreamAddr   string `json:"upstream_addr"`
	UpstreamID     string `json:"upstream_id"`
	LogRequests    bool   `json:"log_requests"`
	LogResponse    bool   `json:"log_response"`
	Web            string `json:"web"`
	GoogleClientID string `json:"google_client_id"`
}

func loadSettings(path string) (settings, error) {
	defaults := settings{
		Port:       8080,
		AdminURL:   "http://192.168.100.227:9180/apisix/admin",
		UpstreamID: "go-time-upstream",
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return defaults, nil
	}
	if err != nil {
		return settings{}, fmt.Errorf("read settings file %s: %w", path, err)
	}

	if err := json.Unmarshal(data, &defaults); err != nil {
		return settings{}, fmt.Errorf("decode settings file %s: %w", path, err)
	}
	if defaults.Port < 1 || defaults.Port > 65535 {
		return settings{}, fmt.Errorf("invalid port %d in settings file %s", defaults.Port, path)
	}
	return defaults, nil
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func envOrDefaultBool(name string, fallback bool) bool {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		if parsed, err := strconv.ParseBool(value); err == nil {
			return parsed
		}
	}
	return fallback
}
