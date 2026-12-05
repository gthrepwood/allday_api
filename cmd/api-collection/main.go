package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"api_collection/internal/apisix"
	"api_collection/internal/auth"
	"api_collection/internal/datastore"
	"api_collection/internal/httpapi"
	"os/signal"
	"syscall"
)

var (
	version   = readVersion()
	commit    = "unknown"
	buildDate = "unknown"
)

func readVersion() string {
	data, err := os.ReadFile("VERSION")
	if err != nil {
		return "dev"
	}
	return string(bytes.TrimSpace(data))
}

func main() {
	log.Printf("Starting api-collection version %s (commit: %s, built: %s)", version, commit, buildDate)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	return runWithConfig(ctx, cfg)
}

func runWithConfig(ctx context.Context, cfg config) error {
	authService, err := auth.NewService(cfg.loginFile, cfg.tokenDir)
	if err != nil {
		return err
	}

	datastoreService, err := datastore.NewSQLService(cfg.datastoreDB)
	if err != nil {
		return err
	}
	datastoreService.SetLogRequests(cfg.logRequests)
	datastoreService.SetLogResponse(cfg.logResponse)

	listener, err := net.Listen("tcp", cfg.listenAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.listenAddr, err)
	}
	defer listener.Close()

	upstream := cfg.upstream
	if upstream == "" {
		upstream, err = discoverUpstreamAddress(cfg.adminURL, listener.Addr())
		if err != nil {
			log.Printf("Detected local APISIX upstream address: ERROR")
			return err
		}
		log.Printf("Detected local APISIX upstream address %s", upstream)
	}

	apisixClient := apisix.Client{
		AdminURL:   cfg.adminURL,
		APIKey:     cfg.apiKey,
		Upstream:   upstream,
		UpstreamID: cfg.upstreamID,
		HTTPClient: &http.Client{Timeout: 10 * time.Second},
	}
	if err := apisixClient.SyncUpstream(ctx); err != nil {
		return err
	}
	for _, route := range cfg.routes {
		if err := apisixClient.SyncRoute(ctx, route); err != nil {
			return err
		}
	}

	log.Printf("Listening on %s", cfg.listenAddr)
	server := &http.Server{Handler: httpapi.NewHandler(authService, cfg.adminToken, datastoreService, cfg.settingsFile, cfg.webURL, cfg.googleClientID, version)}
	serveErrors := make(chan error, 1)
	go func() {
		serveErrors <- server.Serve(listener)
	}()

	select {
	case err := <-serveErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		datastoreService.Flush()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown HTTP server: %w", err)
		}
		return nil
	}
}

func discoverUpstreamAddress(adminURL string, listenAddr net.Addr) (string, error) {
	admin, err := url.Parse(adminURL)
	if err != nil {
		return "", fmt.Errorf("detect local APISIX upstream address: parse Admin API URL: %w", err)
	}
	if (admin.Scheme != "http" && admin.Scheme != "https") || admin.Hostname() == "" {
		return "", fmt.Errorf("detect local APISIX upstream address: invalid Admin API URL %q", adminURL)
	}

	port := admin.Port()
	if port == "" {
		if admin.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	conn, err := net.Dial("udp", net.JoinHostPort(admin.Hostname(), port))
	if err != nil {
		return "", fmt.Errorf("detect local APISIX upstream address via %s: %w", admin.Host, err)
	}
	defer conn.Close()

	localAddr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || localAddr.IP == nil || localAddr.IP.IsUnspecified() {
		return "", fmt.Errorf("detect local APISIX upstream address via %s: no local IP address", admin.Host)
	}
	tcpAddr, ok := listenAddr.(*net.TCPAddr)
	if !ok || tcpAddr.Port < 1 || tcpAddr.Port > 65535 {
		return "", fmt.Errorf("detect local APISIX upstream address: invalid listener address %v", listenAddr)
	}

	hostPort := net.JoinHostPort(localAddr.IP.String(), strconv.Itoa(tcpAddr.Port))
	return (&url.URL{Scheme: "http", Host: hostPort}).String(), nil
}
