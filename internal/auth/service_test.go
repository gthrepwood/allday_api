package auth

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestLoginPersistsTokenAcrossRestart(t *testing.T) {
	tempDir := t.TempDir()
	loginFile := filepath.Join(tempDir, "logins.json")
	tokenDir := filepath.Join(tempDir, "access_tokens")
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	loginData := fmt.Sprintf("{\"users\":{\"alice\":\"%s\"}}", passwordHash)
	if err := os.WriteFile(loginFile, []byte(loginData), 0600); err != nil {
		t.Fatal(err)
	}

	service, err := NewService(loginFile, tokenDir)
	if err != nil {
		t.Fatal(err)
	}
	dirInfo, err := os.Stat(tokenDir)
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0700 {
		t.Fatalf("token directory permissions = %o, want 700", dirInfo.Mode().Perm())
	}
	start := time.Now()
	token, err := service.Login("alice", "secret")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if token == "" {
		t.Fatal("Login() returned an empty token")
	}

	restartedService, err := NewService(loginFile, tokenDir)
	if err != nil {
		t.Fatal(err)
	}
	loginName, err := restartedService.WhoAmI(token)
	if err != nil {
		t.Fatalf("WhoAmI() after restart error = %v", err)
	}
	if loginName != "alice" {
		t.Fatalf("WhoAmI() = %q, want alice", loginName)
	}

	entries, err := os.ReadDir(tokenDir)
	if err != nil {
		t.Fatal(err)
	}
	if countTokenFiles(entries) != 1 {
		t.Fatalf("stored token files = %d, want 1", countTokenFiles(entries))
	}
	data, err := os.ReadFile(filepath.Join(tokenDir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	tokenInfo, err := os.Stat(filepath.Join(tokenDir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if tokenInfo.Mode().Perm() != 0600 {
		t.Fatalf("token record permissions = %o, want 600", tokenInfo.Mode().Perm())
	}
	if strings.Contains(string(data), token) {
		t.Fatal("access token was stored in plaintext")
	}
	var record tokenRecord
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	if remaining := record.ExpiresAt.Sub(start); remaining < TokenLifetime-time.Second || remaining > TokenLifetime+time.Second {
		t.Fatalf("token lifetime = %v, want about %v", remaining, TokenLifetime)
	}
}

func TestLoginReusesUnexpiredToken(t *testing.T) {
	tempDir := t.TempDir()
	loginFile := filepath.Join(tempDir, "logins.json")
	tokenDir := filepath.Join(tempDir, "access_tokens")
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	loginData := fmt.Sprintf("{\"users\":{\"alice\":\"%s\"}}", passwordHash)
	if err := os.WriteFile(loginFile, []byte(loginData), 0600); err != nil {
		t.Fatal(err)
	}

	service, err := NewService(loginFile, tokenDir)
	if err != nil {
		t.Fatal(err)
	}

	first, err := service.Login("alice", "secret")
	if err != nil {
		t.Fatal(err)
	}

	second, err := service.Login("alice", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if second != first {
		t.Fatalf("Login() reused token = %q, want %q", second, first)
	}

	entries, err := os.ReadDir(tokenDir)
	if err != nil {
		t.Fatal(err)
	}
	if countTokenFiles(entries) != 1 {
		t.Fatalf("stored token files = %d, want 1", countTokenFiles(entries))
	}
}

func TestLoginGeneratesNewTokenAfterExpiry(t *testing.T) {
	tempDir := t.TempDir()
	loginFile := filepath.Join(tempDir, "logins.json")
	tokenDir := filepath.Join(tempDir, "access_tokens")
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	loginData := fmt.Sprintf("{\"users\":{\"alice\":\"%s\"}}", passwordHash)
	if err := os.WriteFile(loginFile, []byte(loginData), 0600); err != nil {
		t.Fatal(err)
	}

	service, err := NewService(loginFile, tokenDir)
	if err != nil {
		t.Fatal(err)
	}

	first, err := service.Login("alice", "secret")
	if err != nil {
		t.Fatal(err)
	}

	// Expire the existing token record.
	entries, err := os.ReadDir(tokenDir)
	if err != nil {
		t.Fatal(err)
	}
	if countTokenFiles(entries) != 1 {
		t.Fatalf("stored token files = %d, want 1", countTokenFiles(entries))
	}
	recordPath := filepath.Join(tokenDir, entries[0].Name())
	var record tokenRecord
	if err := json.Unmarshal([]byte(mustReadFile(recordPath)), &record); err != nil {
		t.Fatal(err)
	}
	record.ExpiresAt = time.Now().UTC().Add(-time.Hour)
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recordPath, data, 0600); err != nil {
		t.Fatal(err)
	}

	second, err := service.Login("alice", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Fatal("Login() reused expired token, expected a new token")
	}

	entries, err = os.ReadDir(tokenDir)
	if err != nil {
		t.Fatal(err)
	}
	if countTokenFiles(entries) != 2 {
		t.Fatalf("stored token files = %d, want 2", countTokenFiles(entries))
	}
}

func mustReadFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return string(data)
}

func TestLoginRejectsInvalidCredentialsAndExpiredTokens(t *testing.T) {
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
	service, err := NewService(loginFile, filepath.Join(tempDir, "access_tokens"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := service.Login("alice", "wrong"); err != ErrInvalidCredentials {
		t.Fatalf("Login() error = %v, want ErrInvalidCredentials", err)
	}
	if _, err := service.Login("unknown-user", "secret"); err != ErrInvalidCredentials {
		t.Fatalf("Login() for unknown user error = %v, want ErrInvalidCredentials", err)
	}
	if _, err := service.WhoAmI("unknown-token"); err != ErrInvalidToken {
		t.Fatalf("WhoAmI() error = %v, want ErrInvalidToken", err)
	}

	token, err := service.Login("alice", "secret")
	if err != nil {
		t.Fatal(err)
	}
	expired, err := json.Marshal(tokenRecord{LoginName: "alice", ExpiresAt: time.Now().Add(-time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(service.tokenPath(token), expired, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.WhoAmI(token); err != ErrInvalidToken {
		t.Fatalf("WhoAmI() for expired token error = %v, want ErrInvalidToken", err)
	}
	if _, err := os.Stat(service.tokenPath(token)); !os.IsNotExist(err) {
		t.Fatalf("expired token record still exists, stat error = %v", err)
	}
	if _, err := service.WhoAmI(""); err != ErrInvalidToken {
		t.Fatalf("WhoAmI() with empty token error = %v, want ErrInvalidToken", err)
	}
}

func TestNewServiceValidatesLoginFile(t *testing.T) {
	tempDir := t.TempDir()
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	validEntry := fmt.Sprintf("{\"users\":{\"alice\":\"%s\"}}", passwordHash)

	tests := []struct {
		name string
		data string
	}{
		{name: "missing users", data: `{"alice":"value"}`},
		{name: "empty hash", data: `{"users":{"alice":""}}`},
		{name: "invalid hash", data: `{"users":{"alice":"not-a-bcrypt-hash"}}`},
		{name: "duplicate username", data: fmt.Sprintf(`{"users":{"alice":"%s","alice":"%s"}}`, passwordHash, passwordHash)},
		{name: "unknown field", data: `{"users":{"alice":"` + string(passwordHash) + `"},"unexpected":true}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			loginFile := filepath.Join(tempDir, test.name)
			if err := os.WriteFile(loginFile, []byte(test.data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := NewService(loginFile, filepath.Join(tempDir, "tokens-"+test.name)); err == nil {
				t.Fatal("NewService() succeeded for invalid login file")
			}
		})
	}

	validLoginFile := filepath.Join(tempDir, "valid")
	if err := os.WriteFile(validLoginFile, []byte(validEntry), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewService(validLoginFile, ""); err == nil {
		t.Fatal("NewService() succeeded with empty token directory")
	}
	tokenPath := filepath.Join(tempDir, "token-path-file")
	if err := os.WriteFile(tokenPath, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewService(validLoginFile, tokenPath); err == nil {
		t.Fatal("NewService() succeeded with a file as token directory")
	}
	if _, err := loadPasswordHashes(tempDir); err == nil {
		t.Fatal("loadPasswordHashes() succeeded with a directory path")
	}
}

func TestNewServiceCreatesMissingRuntimePaths(t *testing.T) {
	tempDir := t.TempDir()
	loginFile := filepath.Join(tempDir, "data", "logins.json")
	tokenDir := filepath.Join(tempDir, "data", "access_tokens")
	service, err := NewService(loginFile, tokenDir)
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{loginFile, tokenDir} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("runtime path %s was not created: %v", path, err)
		}
	}
	data, err := os.ReadFile(loginFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{\n  \"users\": {}\n}\n" {
		t.Fatalf("new login file content = %q, want empty users mapping", data)
	}
	if _, err := service.Login("alice", "secret"); err != ErrNoUsersConfigured {
		t.Fatalf("Login() error = %v, want ErrNoUsersConfigured", err)
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	loginData := fmt.Sprintf("{\"users\":{\"alice\":\"%s\"}}", passwordHash)
	if err := os.WriteFile(loginFile, []byte(loginData), 0600); err != nil {
		t.Fatal(err)
	}
	restartedService, err := NewService(loginFile, tokenDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restartedService.Login("alice", "secret"); err != nil {
		t.Fatalf("Login() after reloading login file error = %v", err)
	}
}

func TestAddUserPersistsJSONAndUpdatesService(t *testing.T) {
	tempDir := t.TempDir()
	loginFile := filepath.Join(tempDir, "data", "logins.json")
	service, err := NewService(loginFile, filepath.Join(tempDir, "tokens"))
	if err != nil {
		t.Fatal(err)
	}

	if err := service.AddUser("alice", "secret"); err != nil {
		t.Fatalf("AddUser() error = %v", err)
	}
	if _, err := service.Login("alice", "secret"); err != nil {
		t.Fatalf("Login() after AddUser() error = %v", err)
	}
	if err := service.AddUser("alice", "another-secret"); err != ErrUserExists {
		t.Fatalf("AddUser() for existing user error = %v, want ErrUserExists", err)
	}
	if err := service.AddUser("  ", "secret"); err != ErrInvalidNewUser {
		t.Fatalf("AddUser() with blank username error = %v, want ErrInvalidNewUser", err)
	}
	if err := service.AddUser("bob", strings.Repeat("x", 73)); err != ErrInvalidNewUser {
		t.Fatalf("AddUser() with long password error = %v, want ErrInvalidNewUser", err)
	}

	info, err := os.Stat(loginFile)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("login file permissions = %o, want 600", info.Mode().Perm())
	}
	data, err := os.ReadFile(loginFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "secret") {
		t.Fatal("login file contains the plaintext password")
	}
	restartedService, err := NewService(loginFile, filepath.Join(tempDir, "tokens"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restartedService.Login("alice", "secret"); err != nil {
		t.Fatalf("Login() after restarting service error = %v", err)
	}
}

func TestAddUserConcurrent(t *testing.T) {
	tempDir := t.TempDir()
	service, err := NewService(
		filepath.Join(tempDir, "logins.json"),
		filepath.Join(tempDir, "tokens"),
	)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- service.AddUser("user-"+string(rune('a'+i)), "secret")
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent AddUser() error = %v", err)
		}
	}

	restarted, err := NewService(
		filepath.Join(tempDir, "logins.json"),
		filepath.Join(tempDir, "tokens"),
	)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 8 {
		if _, err := restarted.Login("user-"+string(rune('a'+i)), "secret"); err != nil {
			t.Fatalf("Login() for concurrent user %d error = %v", i, err)
		}
	}
}

func TestWhoAmIReportsDamagedTokenRecord(t *testing.T) {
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
	service, err := NewService(loginFile, filepath.Join(tempDir, "tokens"))
	if err != nil {
		t.Fatal(err)
	}
	token := "damaged-token"
	if err := os.WriteFile(service.tokenPath(token), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.WhoAmI(token); err == nil || err == ErrInvalidToken {
		t.Fatalf("WhoAmI() error = %v, want token record decode error", err)
	}

	incompleteToken := "incomplete-token"
	if err := os.WriteFile(service.tokenPath(incompleteToken), []byte(`{"expires_at":"2030-01-01T00:00:00Z"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.WhoAmI(incompleteToken); err == nil || err == ErrInvalidToken {
		t.Fatalf("WhoAmI() error = %v, want incomplete token record error", err)
	}

	directoryToken := "directory-token"
	if err := os.Mkdir(service.tokenPath(directoryToken), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := service.WhoAmI(directoryToken); err == nil || err == ErrInvalidToken {
		t.Fatalf("WhoAmI() error = %v, want token read error", err)
	}
}

func TestLoginReportsTokenStorageError(t *testing.T) {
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
	tokenDir := filepath.Join(tempDir, "tokens")
	service, err := NewService(loginFile, tokenDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tokenDir, tokenDir+".moved"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Login("alice", "secret"); err == nil {
		t.Fatal("Login() succeeded without token storage directory")
	}
}

func countTokenFiles(entries []os.DirEntry) int {
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() && entry.Name() != "token_index.json" {
			count++
		}
	}
	return count
}
