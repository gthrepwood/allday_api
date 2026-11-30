package secrets

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var loadMu sync.Mutex

type Store struct {
	AdminKey   string `json:"adminkey"`
	AdminToken string `json:"admin_token"`
}

func Load(path, legacyPath, envAdminKey string, envAdminToken ...string) (Store, error) {
	loadMu.Lock()
	defer loadMu.Unlock()

	if path == "" {
		return Store{}, fmt.Errorf("secrets file path must not be empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return Store{}, fmt.Errorf("create secrets directory: %w", err)
	}

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		adminToken := ""
		if len(envAdminToken) > 0 {
			adminToken = strings.TrimSpace(envAdminToken[0])
		}
		store := Store{
			AdminKey:   strings.TrimSpace(envAdminKey),
			AdminToken: adminToken,
		}
		if store.AdminKey == "" {
			store.AdminKey, err = readLegacyAdminKey(legacyPath)
			if err != nil {
				return Store{}, err
			}
		}
		if store.AdminToken == "" {
			store.AdminToken, err = newAdminToken()
			if err != nil {
				return Store{}, err
			}
		}
		if err := writeStore(path, store); err != nil {
			return Store{}, err
		}
		if store.AdminKey == "" {
			return store, fmt.Errorf("adminkey is missing; set it in %s or APISIX_API_KEY", path)
		}
		if err := removeLegacyFile(legacyPath); err != nil {
			return Store{}, err
		}
		return store, nil
	}
	if err != nil {
		return Store{}, fmt.Errorf("read secrets file %s: %w", path, err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		return Store{}, fmt.Errorf("secure secrets file %s: %w", path, err)
	}

	var store Store
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&store); err != nil {
		return Store{}, fmt.Errorf("decode secrets file %s: %w", path, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Store{}, fmt.Errorf("decode secrets file %s: expected one JSON object", path)
	}

	store.AdminKey = strings.TrimSpace(store.AdminKey)
	store.AdminToken = strings.TrimSpace(store.AdminToken)
	changed := false
	if envAdminKey = strings.TrimSpace(envAdminKey); envAdminKey != "" && envAdminKey != store.AdminKey {
		store.AdminKey = envAdminKey
		changed = true
	}
	if len(envAdminToken) > 0 {
		if envToken := strings.TrimSpace(envAdminToken[0]); envToken != "" && envToken != store.AdminToken {
			store.AdminToken = envToken
			changed = true
		}
	}
	if store.AdminKey == "" && envAdminKey == "" {
		store.AdminKey, err = readLegacyAdminKey(legacyPath)
		if err != nil {
			return Store{}, err
		}
		changed = store.AdminKey != ""
	}
	if store.AdminToken == "" {
		store.AdminToken, err = newAdminToken()
		if err != nil {
			return Store{}, err
		}
		changed = true
	}
	if changed {
		if err := writeStore(path, store); err != nil {
			return Store{}, err
		}
	}
	if store.AdminKey == "" {
		return store, fmt.Errorf("adminkey is missing; set it in %s or APISIX_API_KEY", path)
	}
	if err := removeLegacyFile(legacyPath); err != nil {
		return Store{}, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		return Store{}, fmt.Errorf("secure secrets file %s: %w", path, err)
	}
	return store, nil
}

func readLegacyAdminKey(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read legacy APISIX key file %s: %w", path, err)
	}
	return strings.TrimSpace(string(data)), nil
}

func newAdminToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate local admin token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func writeStore(path string, store Store) error {
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return fmt.Errorf("encode secrets file: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".secrets-*")
	if err != nil {
		return fmt.Errorf("create secrets file: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	if err := tmp.Chmod(0600); err != nil {
		return fmt.Errorf("set secrets file permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("write secrets file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("flush secrets file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close secrets file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("save secrets file: %w", err)
	}
	return nil
}

func removeLegacyFile(path string) error {
	if path == "" {
		return nil
	}
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("remove legacy APISIX key file %s: %w", path, err)
	}
	return nil
}
