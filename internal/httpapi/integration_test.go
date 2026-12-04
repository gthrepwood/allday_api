package httpapi

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

var (
	testBaseURL    = flag.String("test.baseurl", "", "Base URL for integration tests (e.g., http://localhost:8080 or https://api.example.com)")
	testAdminToken = flag.String("test.admintoken", "", "Admin token for creating test user (from data/secrets.json)")
	testUsername   = flag.String("test.username", "test-user", "Username for test account")
	testPassword   = flag.String("test.password", "test-password", "Password for test account")
	testDatastore  = flag.String("test.datastore", "test-datastore", "Datastore name for tests")
	testKey        = flag.String("test.key", "test-key", "Key for tests")
	testValue      = flag.String("test.value", "test-value", "Value for tests")
)

func getBearerToken(t *testing.T, baseURL, adminToken, username, password string) string {
	client := &http.Client{Timeout: 10 * time.Second}

	// Create test user (409 if already exists is OK)
	newUserURL := fmt.Sprintf("%s/newuser", baseURL)
	body := fmt.Sprintf(`{"token":"%s","username":"%s","password":"%s"}`, adminToken, username, password)
	req, _ := http.NewRequest("POST", newUserURL, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("HTTP newuser failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 && resp.StatusCode != 409 {
		t.Fatalf("HTTP newuser returned %d", resp.StatusCode)
	}

	// Login to get bearer token
	loginURL := fmt.Sprintf("%s/login", baseURL)
	body = fmt.Sprintf(`{"loginname":"%s","password":"%s"}`, username, password)
	req, _ = http.NewRequest("POST", loginURL, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("HTTP login failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("HTTP login returned %d", resp.StatusCode)
	}

	var result struct {
		AccessToken string `json:"AccesToken"`
		Version     string `json:"Version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("Failed to decode login response: %v", err)
	}
	if result.AccessToken == "" {
		t.Fatalf("Login did not return AccesToken")
	}
	// Version field is optional (added in v1.0.12+)
	return result.AccessToken
}

func TestIntegrationWorkflow(t *testing.T) {
	if *testBaseURL == "" {
		t.Skip("Skipping integration test: -test.baseurl not provided")
	}
	if *testAdminToken == "" {
		t.Skip("Skipping integration test: -test.admintoken not provided")
	}

	baseURL := *testBaseURL
	adminToken := *testAdminToken

	// Convert to HTTP URL for API calls
	httpURL := baseURL
	wsURL := baseURL
	if len(httpURL) >= 7 && httpURL[:7] == "http://" {
		httpURL = httpURL
		wsURL = "ws://" + httpURL[7:]
	} else if len(httpURL) >= 8 && httpURL[:8] == "https://" {
		httpURL = httpURL
		wsURL = "wss://" + httpURL[8:]
	}

	// Get bearer token by creating user and logging in
	token := getBearerToken(t, baseURL, adminToken, *testUsername, *testPassword)

	t.Run("Workflow", func(t *testing.T) {
		client := &http.Client{Timeout: 10 * time.Second}

		// Add key
		addURL := fmt.Sprintf("%s/addkey", httpURL)
		reqBody := fmt.Sprintf(`{"datastore":"%s","key":"%s","value":"%s"}`, *testDatastore, *testKey, *testValue)
		req, _ := http.NewRequest("POST", addURL, strings.NewReader(reqBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("HTTP addkey failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != 201 {
			t.Fatalf("HTTP addkey returned %d", resp.StatusCode)
		}

		// List keys
		listURL := fmt.Sprintf("%s/keysindatastore?datastore=%s", httpURL, *testDatastore)
		req, _ = http.NewRequest("GET", listURL, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err = client.Do(req)
		if err != nil {
			t.Fatalf("HTTP list keys failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("HTTP list keys returned %d", resp.StatusCode)
		}

		// Delete key
		delURL := fmt.Sprintf("%s/delete", httpURL)
		delBody := fmt.Sprintf(`{"datastore":"%s","key":"%s"}`, *testDatastore, *testKey)
		req, _ = http.NewRequest("DELETE", delURL, strings.NewReader(delBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err = client.Do(req)
		if err != nil {
			t.Fatalf("HTTP delete failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("HTTP delete returned %d", resp.StatusCode)
		}
	})

	t.Run("WebSocket", func(t *testing.T) {
		wsURL := fmt.Sprintf("%s/getdatastorews?token=%s", wsURL, token)
		dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
		conn, _, err := dialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatalf("WebSocket dial failed: %v", err)
		}
		defer conn.Close()

		client := &http.Client{Timeout: 10 * time.Second}

		// Add key to trigger event
		addURL := fmt.Sprintf("%s/addkey", httpURL)
		reqBody := fmt.Sprintf(`{"datastore":"%s","key":"%s","value":"%s"}`, *testDatastore, *testKey, *testValue)
		req, _ := http.NewRequest("POST", addURL, strings.NewReader(reqBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("HTTP addkey failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != 201 {
			t.Fatalf("HTTP addkey returned %d", resp.StatusCode)
		}

		// Wait for add event
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("WebSocket read failed: %v", err)
		}
		var event map[string]interface{}
		if err := json.Unmarshal(msg, &event); err != nil {
			t.Fatalf("JSON parse failed: %v", err)
		}
		if event["action"] != "add" || event["datastore"] != *testDatastore || event["key"] != *testKey {
			t.Fatalf("Unexpected add event: %+v", event)
		}

		// Delete key to trigger event
		delURL := fmt.Sprintf("%s/delete", httpURL)
		delBody := fmt.Sprintf(`{"datastore":"%s","key":"%s"}`, *testDatastore, *testKey)
		req, _ = http.NewRequest("DELETE", delURL, strings.NewReader(delBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err = client.Do(req)
		if err != nil {
			t.Fatalf("HTTP delete failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("HTTP delete returned %d", resp.StatusCode)
		}

		// Wait for delete event
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, msg, err = conn.ReadMessage()
		if err != nil {
			t.Fatalf("WebSocket read failed: %v", err)
		}
		if err := json.Unmarshal(msg, &event); err != nil {
			t.Fatalf("JSON parse failed: %v", err)
		}
		if event["action"] != "delete" || event["datastore"] != *testDatastore || event["key"] != *testKey {
			t.Fatalf("Unexpected delete event: %+v", event)
		}
	})
}
