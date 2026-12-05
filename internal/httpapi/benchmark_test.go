package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"api_collection/internal/auth"
	"api_collection/internal/datastore"

	"golang.org/x/crypto/bcrypt"
)

func newBenchHandler(b *testing.B) (http.Handler, string) {
	b.Helper()
	tempDir := b.TempDir()
	hash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.DefaultCost)
	if err != nil {
		b.Fatal(err)
	}
	loginData, err := json.Marshal(map[string]map[string]string{
		"users": {"alice": string(hash)},
	})
	if err != nil {
		b.Fatal(err)
	}
	loginFile := filepath.Join(tempDir, "logins.json")
	if err := os.WriteFile(loginFile, loginData, 0600); err != nil {
		b.Fatal(err)
	}
	authenticator, err := auth.NewService(loginFile, filepath.Join(tempDir, "access_tokens"))
	if err != nil {
		b.Fatal(err)
	}
	store, err := datastore.NewService(filepath.Join(tempDir, "datastores"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = store.Flush() })
	settingsFile := filepath.Join(tempDir, "settings.json")
	if err := os.WriteFile(settingsFile, []byte(`{"port":8080,"admin_url":"http://127.0.0.1:9180/apisix/admin","upstream_addr":"","upstream_id":"go-time-upstream","log_requests":false}`), 0600); err != nil {
		b.Fatal(err)
	}
	handler := NewHandler(authenticator, "local-admin-token", store, settingsFile, "", "", "bench-version")

	loginReq := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
	loginResp := httptest.NewRecorder()
	handler.ServeHTTP(loginResp, loginReq)
	if loginResp.Code != http.StatusOK {
		b.Fatalf("POST /login status = %d: %s", loginResp.Code, loginResp.Body.String())
	}
	var body struct {
		AccessToken string `json:"AccesToken"`
	}
	if err := json.Unmarshal(loginResp.Body.Bytes(), &body); err != nil {
		b.Fatal(err)
	}
	if body.AccessToken == "" {
		b.Fatal("login did not return an access token")
	}
	return handler, body.AccessToken
}

func benchAddKey(handler http.Handler, token, datastore, key, value string) int {
	body := fmt.Sprintf(`{"datastore":%q,"key":%q,"value":%q}`, datastore, key, value)
	req := httptest.NewRequest(http.MethodPost, "/addkey", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Code
}

func BenchmarkHTTPTime(b *testing.B) {
	handler, _ := newBenchHandler(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/time", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("GET /time status = %d", rec.Code)
		}
	}
}

func BenchmarkHTTPLogin(b *testing.B) {
	handler, _ := newBenchHandler(b)
	body := `{"loginname":"alice","password":"secret"}`
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("POST /login status = %d: %s", rec.Code, rec.Body.String())
		}
	}
}

func BenchmarkHTTPWhoAmI(b *testing.B) {
	handler, token := newBenchHandler(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/whoami", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("GET /whoami status = %d: %s", rec.Code, rec.Body.String())
		}
	}
}

func BenchmarkHTTPAddKey(b *testing.B) {
	handler, token := newBenchHandler(b)
	var ctr int64
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := atomic.AddInt64(&ctr, 1)
		if code := benchAddKey(handler, token, "app", fmt.Sprintf("key-%d", n), fmt.Sprintf("value-%d", n)); code != http.StatusCreated {
			b.Fatalf("POST /addkey status = %d", code)
		}
	}
}

func BenchmarkHTTPAddKeyParallel(b *testing.B) {
	handler, token := newBenchHandler(b)
	var ctr int64
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			n := atomic.AddInt64(&ctr, 1)
			if code := benchAddKey(handler, token, "app", fmt.Sprintf("key-%d", n), fmt.Sprintf("value-%d", n)); code != http.StatusCreated {
				b.Errorf("POST /addkey status = %d", code)
				return
			}
		}
	})
}

func BenchmarkHTTPGetKey(b *testing.B) {
	handler, token := newBenchHandler(b)
	for i := 0; i < 100; i++ {
		if code := benchAddKey(handler, token, "app", fmt.Sprintf("key-%d", i), fmt.Sprintf("value-%d", i)); code != http.StatusCreated {
			b.Fatalf("seed addkey status = %d", code)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/get?datastore=app&key=key-0", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("GET /get status = %d: %s", rec.Code, rec.Body.String())
		}
	}
}

func BenchmarkHTTPGetDatastore(b *testing.B) {
	handler, token := newBenchHandler(b)
	for i := 0; i < 100; i++ {
		if code := benchAddKey(handler, token, "app", fmt.Sprintf("key-%d", i), fmt.Sprintf("value-%d", i)); code != http.StatusCreated {
			b.Fatalf("seed addkey status = %d", code)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/getdatastore?datastore=app", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("GET /getdatastore status = %d: %s", rec.Code, rec.Body.String())
		}
	}
}

func BenchmarkHTTPParallelTime(b *testing.B) {
	handler, _ := newBenchHandler(b)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			req := httptest.NewRequest(http.MethodGet, "/time", nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				b.Errorf("GET /time status = %d", rec.Code)
				return
			}
		}
	})
}
