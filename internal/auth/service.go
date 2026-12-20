package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type bigInt = big.Int

const TokenLifetime = 60 * time.Minute

const tokenCacheTTL = 5 * time.Second

var (
	ErrInvalidCredentials = errors.New("invalid login credentials")
	ErrInvalidToken       = errors.New("invalid or expired access token")
	ErrNoUsersConfigured  = errors.New("no login accounts are configured")
	ErrInvalidNewUser     = errors.New("invalid new user")
	ErrUserExists         = errors.New("login name already exists")
	ErrInvalidGoogleToken = errors.New("invalid Google ID token")
	loginFileMu           sync.Mutex
)

type Service struct {
	mu             sync.RWMutex
	passwordHashes map[string]string
	loginFile      string
	tokenDir       string
	tokenCache     map[string]*tokenCacheEntry
}

type tokenCacheEntry struct {
	loginName string
	expiresAt time.Time
	modTime   time.Time
	loadedAt  time.Time
}

type loginFile struct {
	Users map[string]string `json:"users"`
}

func (l *loginFile) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil {
		return err
	}
	if start != json.Delim('{') {
		return fmt.Errorf("login file must be a JSON object")
	}

	l.Users = nil
	seenTopLevel := map[string]bool{}
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return err
		}
		key, ok := keyToken.(string)
		if !ok {
			return fmt.Errorf("login file contains a non-string field name")
		}
		if seenTopLevel[key] {
			return fmt.Errorf("duplicate JSON field %q", key)
		}
		seenTopLevel[key] = true
		if key != "users" {
			var unknown any
			if err := decoder.Decode(&unknown); err != nil {
				return err
			}
			return fmt.Errorf("unknown JSON field %q", key)
		}

		usersStart, err := decoder.Token()
		if err != nil {
			return err
		}
		if usersStart == nil {
			l.Users = map[string]string{}
			continue
		}
		if usersStart != json.Delim('{') {
			return fmt.Errorf("users must be a JSON object")
		}
		l.Users = map[string]string{}
		seenUsers := map[string]bool{}
		for decoder.More() {
			userToken, err := decoder.Token()
			if err != nil {
				return err
			}
			loginName, ok := userToken.(string)
			if !ok {
				return fmt.Errorf("users contains a non-string username")
			}
			if seenUsers[loginName] {
				return fmt.Errorf("duplicate username %q", loginName)
			}
			seenUsers[loginName] = true
			var passwordHash string
			if err := decoder.Decode(&passwordHash); err != nil {
				return err
			}
			l.Users[loginName] = passwordHash
		}
		if _, err := decoder.Token(); err != nil {
			return err
		}
	}
	if _, err := decoder.Token(); err != nil {
		return err
	}
	if l.Users == nil {
		return fmt.Errorf("missing users field")
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return err
	}
	return nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return fmt.Errorf("expected one JSON value")
		}
		return err
	}
	return nil
}

type tokenRecord struct {
	LoginName string    `json:"loginname"`
	ExpiresAt time.Time `json:"expires_at"`
}

func NewService(loginFile, tokenDir string) (*Service, error) {
	if err := ensureLoginFile(loginFile); err != nil {
		return nil, err
	}
	passwordHashes, err := loadPasswordHashes(loginFile)
	if err != nil {
		return nil, err
	}
	if tokenDir == "" {
		return nil, fmt.Errorf("token storage directory must not be empty")
	}
	if err := os.MkdirAll(tokenDir, 0700); err != nil {
		return nil, fmt.Errorf("create token storage directory: %w", err)
	}
	if err := os.Chmod(tokenDir, 0700); err != nil {
		return nil, fmt.Errorf("set token storage directory permissions: %w", err)
	}
	info, err := os.Stat(tokenDir)
	if err != nil {
		return nil, fmt.Errorf("inspect token storage directory: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("token storage path is not a directory")
	}

	service := &Service{passwordHashes: passwordHashes, loginFile: loginFile, tokenDir: tokenDir, tokenCache: make(map[string]*tokenCacheEntry)}
	if err := service.CleanupExpiredTokens(); err != nil {
		return nil, fmt.Errorf("cleanup expired tokens: %w", err)
	}
	return service, nil
}

func (s *Service) CleanupExpiredTokens() error {
	entries, err := os.ReadDir(s.tokenDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read token directory: %w", err)
	}

	now := time.Now().UTC()
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		path := filepath.Join(s.tokenDir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			log.Printf("read token record %q: %v", path, err)
			continue
		}
		var record tokenRecord
		if err := json.Unmarshal(data, &record); err != nil || record.LoginName == "" || record.ExpiresAt.IsZero() {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Printf("remove malformed token record %q: %v", path, err)
			} else {
				removed++
			}
			continue
		}
		if !now.Before(record.ExpiresAt) {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Printf("remove expired token record %q: %v", path, err)
			} else {
				removed++
			}
		}
	}
	log.Printf("removed %d expired token records", removed)
	return nil
}

func (s *Service) Login(loginName, password string) (string, error) {
	s.mu.RLock()
	if len(s.passwordHashes) == 0 {
		s.mu.RUnlock()
		return "", ErrNoUsersConfigured
	}
	loginName = strings.TrimSpace(loginName)
	passwordHash, ok := s.passwordHashes[loginName]
	s.mu.RUnlock()
	if !ok || bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)) != nil {
		return "", ErrInvalidCredentials
	}

	if existing, err := s.findValidToken(loginName); err == nil && existing != "" {
		return existing, nil
	}

	randomToken := make([]byte, 32)
	if _, err := rand.Read(randomToken); err != nil {
		return "", fmt.Errorf("generate access token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(randomToken)
	record := tokenRecord{
		LoginName: loginName,
		ExpiresAt: time.Now().UTC().Add(TokenLifetime),
	}
	data, err := json.Marshal(record)
	if err != nil {
		return "", fmt.Errorf("encode token record: %w", err)
	}
	if err := s.writeTokenRecord(token, data); err != nil {
		return "", err
	}
	if err := s.saveLoginTokenIndex(loginName, token); err != nil {
		return "", err
	}
	return token, nil
}

// LoginWithGoogle verifies a Google ID token and returns an access token.
// If the user doesn't exist yet, a new account is created with a random password.
// The Google client ID must be configured for the audience check.
func (s *Service) LoginWithGoogle(ctx context.Context, idToken, googleClientID string) (string, error) {
	if idToken == "" {
		return "", ErrInvalidGoogleToken
	}
	if googleClientID == "" {
		return "", fmt.Errorf("google client ID not configured")
	}

	// Parse the token to get the kid from header
	parser := jwt.NewParser(jwt.WithoutClaimsValidation())
	token, _, err := parser.ParseUnverified(idToken, jwt.MapClaims{})
	if err != nil {
		return "", fmt.Errorf("parse ID token: %w", err)
	}

	kid, ok := token.Header["kid"].(string)
	if !ok || kid == "" {
		return "", fmt.Errorf("missing kid in token header")
	}

	// Fetch Google's JWKS
	jwks, err := fetchGoogleJWKS(ctx)
	if err != nil {
		return "", fmt.Errorf("fetch Google JWKS: %w", err)
	}

	// Find the matching key
	var key *rsa.PublicKey
	for _, k := range jwks.Keys {
		if k.Kid == kid {
			key, err = jwt.ParseRSAPublicKeyFromPEM([]byte(k.PublicKeyPEM()))
			if err != nil {
				return "", fmt.Errorf("parse RSA public key: %w", err)
			}
			break
		}
	}
	if key == nil {
		return "", fmt.Errorf("no matching key found for kid: %s", kid)
	}

	// Parse and verify the token with the key.
	// Google ID tokens are always issued by https://accounts.google.com; pass a single
	// WithIssuer (golang-jwt v5 overwrites expectedIss on each call, it does not append).
	claims := jwt.MapClaims{}
	_, err = jwt.ParseWithClaims(idToken, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return key, nil
	}, jwt.WithAudience(googleClientID), jwt.WithIssuer("https://accounts.google.com"))
	if err != nil {
		return "", fmt.Errorf("verify ID token: %w (expected audience %q, token aud=%v iss=%v)", err, googleClientID, claims["aud"], claims["iss"])
	}

	// Extract email from claims
	emailRaw, ok := claims["email"]
	if !ok {
		return "", fmt.Errorf("no email in Google ID token")
	}
	emailStr := strings.TrimSpace(fmt.Sprintf("%v", emailRaw))
	if emailStr == "" {
		return "", fmt.Errorf("empty email in Google ID token")
	}

	// Check if user exists (by email as login name)
	loginName := emailStr

	s.mu.RLock()
	_, exists := s.passwordHashes[loginName]
	s.mu.RUnlock()

	if !exists {
		// Create new user with random password (they'll only login via Google)
		randomPassword := make([]byte, 32)
		if _, err := rand.Read(randomPassword); err != nil {
			return "", fmt.Errorf("generate random password: %w", err)
		}
		passwordHash, err := bcrypt.GenerateFromPassword(randomPassword, bcrypt.DefaultCost)
		if err != nil {
			return "", fmt.Errorf("hash random password: %w", err)
		}

		loginFileMu.Lock()
		s.mu.Lock()
		updated := make(map[string]string, len(s.passwordHashes)+1)
		for name, hash := range s.passwordHashes {
			updated[name] = hash
		}
		updated[loginName] = string(passwordHash)
		data, err := json.MarshalIndent(loginFile{Users: updated}, "", "  ")
		if err != nil {
			s.mu.Unlock()
			loginFileMu.Unlock()
			return "", fmt.Errorf("encode login file: %w", err)
		}
		data = append(data, '\n')
		if err := writeAtomicFile(s.loginFile, data, ".logins-*"); err != nil {
			s.mu.Unlock()
			loginFileMu.Unlock()
			return "", fmt.Errorf("save new login: %w", err)
		}
		s.passwordHashes = updated
		s.mu.Unlock()
		loginFileMu.Unlock()
	}

	// Now get or create token for this user
	if existing, err := s.findValidToken(loginName); err == nil && existing != "" {
		return existing, nil
	}

	randomToken := make([]byte, 32)
	if _, err := rand.Read(randomToken); err != nil {
		return "", fmt.Errorf("generate access token: %w", err)
	}
	accessToken := base64.RawURLEncoding.EncodeToString(randomToken)
	record := tokenRecord{
		LoginName: loginName,
		ExpiresAt: time.Now().UTC().Add(TokenLifetime),
	}
	data, err := json.Marshal(record)
	if err != nil {
		return "", fmt.Errorf("encode token record: %w", err)
	}
	if err := s.writeTokenRecord(accessToken, data); err != nil {
		return "", err
	}
	if err := s.saveLoginTokenIndex(loginName, accessToken); err != nil {
		return "", err
	}
	return accessToken, nil
}

// googleJWKS represents the JSON Web Key Set from Google
type googleJWKS struct {
	Keys []googleJWK `json:"keys"`
}

type googleJWK struct {
	Kid string `json:"kid"`
	Kty string `json:"kty"`
	N   string `json:"n"`
	E   string `json:"e"`
	Alg string `json:"alg"`
	Use string `json:"use"`
}

func (k *googleJWK) PublicKeyPEM() string {
	// Convert JWK to PEM format
	nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
	if err != nil {
		return ""
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
	if err != nil {
		return ""
	}

	var e int
	for _, b := range eBytes {
		e = e<<8 + int(b)
	}

	n := new(bigInt).SetBytes(nBytes)
	pubKey := &rsa.PublicKey{N: n, E: e}

	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: x509.MarshalPKCS1PublicKey(pubKey),
	})
	return string(pemBytes)
}

var googleJWKSCache struct {
	mu        sync.RWMutex
	jwks      *googleJWKS
	fetchedAt time.Time
}

func fetchGoogleJWKS(ctx context.Context) (*googleJWKS, error) {
	googleJWKSCache.mu.RLock()
	if googleJWKSCache.jwks != nil && time.Since(googleJWKSCache.fetchedAt) < 24*time.Hour {
		jwks := googleJWKSCache.jwks
		googleJWKSCache.mu.RUnlock()
		return jwks, nil
	}
	googleJWKSCache.mu.RUnlock()

	googleJWKSCache.mu.Lock()
	defer googleJWKSCache.mu.Unlock()

	// Double-check after acquiring lock
	if googleJWKSCache.jwks != nil && time.Since(googleJWKSCache.fetchedAt) < 24*time.Hour {
		return googleJWKSCache.jwks, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.googleapis.com/oauth2/v3/certs", nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	var jwks googleJWKS
	if err := json.NewDecoder(resp.Body).Decode(&jwks); err != nil {
		return nil, err
	}

	googleJWKSCache.jwks = &jwks
	googleJWKSCache.fetchedAt = time.Now()
	return &jwks, nil
}

func (s *Service) findValidToken(loginName string) (string, error) {
	index, err := s.loadLoginTokenIndex()
	if err != nil {
		return "", err
	}
	token, ok := index[loginName]
	if !ok || token == "" {
		return "", nil
	}
	path := s.tokenPath(token)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var record tokenRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return "", nil
	}
	if record.LoginName != loginName || record.ExpiresAt.IsZero() {
		return "", nil
	}
	if !time.Now().Before(record.ExpiresAt) {
		return "", nil
	}
	return token, nil
}

func (s *Service) loginTokenIndexPath() string {
	return filepath.Join(s.tokenDir, "token_index.json")
}

func (s *Service) loadLoginTokenIndex() (map[string]string, error) {
	data, err := os.ReadFile(s.loginTokenIndexPath())
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	index := map[string]string{}
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, err
	}
	return index, nil
}

func (s *Service) saveLoginTokenIndex(loginName, token string) error {
	index, err := s.loadLoginTokenIndex()
	if err != nil {
		return err
	}
	index[loginName] = token
	data, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return fmt.Errorf("encode login token index: %w", err)
	}
	data = append(data, '\n')
	return writeAtomicFile(s.loginTokenIndexPath(), data, ".token-index-*")
}

func (s *Service) AddUser(loginName, password string) error {
	loginName = strings.TrimSpace(loginName)
	if loginName == "" || len(loginName) > 128 || strings.ContainsAny(loginName, "\r\n") ||
		password == "" || len(password) > 72 {
		return ErrInvalidNewUser
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash new user password: %w", err)
	}

	loginFileMu.Lock()
	defer loginFileMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.passwordHashes[loginName]; exists {
		return ErrUserExists
	}
	updated := make(map[string]string, len(s.passwordHashes)+1)
	for name, hash := range s.passwordHashes {
		updated[name] = hash
	}
	updated[loginName] = string(passwordHash)
	data, err := json.MarshalIndent(loginFile{Users: updated}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode login file: %w", err)
	}
	data = append(data, '\n')
	if err := writeAtomicFile(s.loginFile, data, ".logins-*"); err != nil {
		return fmt.Errorf("save new login: %w", err)
	}
	s.passwordHashes = updated
	return nil
}

// ListUsers returns the sorted list of configured login names.
func (s *Service) ListUsers() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	names := make([]string, 0, len(s.passwordHashes))
	for name := range s.passwordHashes {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (s *Service) WhoAmI(token string) (string, error) {
	if token == "" {
		return "", ErrInvalidToken
	}

	path := s.tokenPath(token)

	s.mu.RLock()
	entry, cached := s.tokenCache[token]
	s.mu.RUnlock()
	if cached && time.Since(entry.loadedAt) < tokenCacheTTL {
		if info, err := os.Stat(path); err == nil && info.ModTime().Equal(entry.modTime) {
			if time.Now().Before(entry.expiresAt) {
				return entry.loginName, nil
			}
		}
	}

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		s.invalidateTokenCache(token)
		return "", ErrInvalidToken
	}
	if err != nil {
		return "", fmt.Errorf("read access token: %w", err)
	}

	var record tokenRecord
	if err := json.Unmarshal(data, &record); err != nil {
		s.invalidateTokenCache(token)
		return "", fmt.Errorf("decode access token record: %w", err)
	}
	if record.LoginName == "" || record.ExpiresAt.IsZero() {
		s.invalidateTokenCache(token)
		return "", fmt.Errorf("access token record is incomplete")
	}
	if !time.Now().Before(record.ExpiresAt) {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("remove expired access token: %w", err)
		}
		s.invalidateTokenCache(token)
		return "", ErrInvalidToken
	}
	if info, err := os.Stat(path); err == nil {
		s.storeTokenCache(token, record.LoginName, record.ExpiresAt, info.ModTime())
	}
	return record.LoginName, nil
}

func (s *Service) storeTokenCache(token, loginName string, expiresAt, modTime time.Time) {
	s.mu.Lock()
	s.tokenCache[token] = &tokenCacheEntry{
		loginName: loginName,
		expiresAt: expiresAt,
		modTime:   modTime,
		loadedAt:  time.Now(),
	}
	s.mu.Unlock()
}

func (s *Service) invalidateTokenCache(token string) {
	s.mu.Lock()
	delete(s.tokenCache, token)
	s.mu.Unlock()
}

func loadPasswordHashes(path string) (map[string]string, error) {
	loginFileMu.Lock()
	defer loginFileMu.Unlock()

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("open login file %s: %w", path, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return map[string]string{}, nil
	}
	var contents loginFile
	if err := json.Unmarshal(data, &contents); err != nil {
		return nil, fmt.Errorf("decode JSON login file %s: %w", path, err)
	}
	passwordHashes := contents.Users
	if passwordHashes == nil {
		return map[string]string{}, nil
	}
	for loginName, passwordHash := range passwordHashes {
		if strings.TrimSpace(loginName) == "" || strings.TrimSpace(passwordHash) == "" {
			return nil, fmt.Errorf("login file %s contains an empty username or password hash", path)
		}
		if _, err := bcrypt.Cost([]byte(passwordHash)); err != nil {
			return nil, fmt.Errorf("invalid bcrypt hash for user %q: %w", loginName, err)
		}
	}
	return passwordHashes, nil
}

func ensureLoginFile(path string) error {
	loginFileMu.Lock()
	defer loginFileMu.Unlock()

	if path == "" {
		return fmt.Errorf("login file path must not be empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create login file directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return fmt.Errorf("create or open login file %s: %w", path, err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return fmt.Errorf("inspect login file %s: %w", path, err)
	}
	if info.Size() == 0 {
		if _, err := file.WriteString("{\n  \"users\": {}\n}\n"); err != nil {
			_ = file.Close()
			return fmt.Errorf("initialize login file %s: %w", path, err)
		}
		if err := file.Sync(); err != nil {
			_ = file.Close()
			return fmt.Errorf("flush login file %s: %w", path, err)
		}
	}
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return fmt.Errorf("secure login file %s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close login file %s: %w", path, err)
	}
	return nil
}

func (s *Service) tokenPath(token string) string {
	hash := sha256.Sum256([]byte(token))
	return filepath.Join(s.tokenDir, hex.EncodeToString(hash[:]))
}

func (s *Service) writeTokenRecord(token string, data []byte) error {
	return writeAtomicFile(s.tokenPath(token), data, ".token-*")
}

func writeAtomicFile(path string, data []byte, pattern string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), pattern)
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	if err := tmp.Chmod(0600); err != nil {
		return fmt.Errorf("set file permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("write file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("flush file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace file: %w", err)
	}
	return nil
}
