package secrets

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestLoadCreatesSecureJSONSecretsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "secrets.json")
	store, err := Load(path, "", "test-admin-key")
	if err != nil {
		t.Fatal(err)
	}
	if store.AdminKey != "test-admin-key" || store.AdminToken == "" {
		t.Fatalf("Load() returned incomplete secrets: key present=%t, token present=%t",
			store.AdminKey != "", store.AdminToken != "")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]string
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("secrets file is not valid JSON: %v", err)
	}
	if decoded["adminkey"] != store.AdminKey || decoded["admin_token"] != store.AdminToken {
		t.Fatal("secrets JSON does not contain the loaded secret values")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("secrets file permissions = %o, want 600", info.Mode().Perm())
	}
}

func TestLoadMigratesLegacyAdminKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data", "secrets.json")
	legacyPath := filepath.Join(dir, "secrets.txt")
	if err := os.WriteFile(legacyPath, []byte(" legacy-key \n"), 0600); err != nil {
		t.Fatal(err)
	}

	store, err := Load(path, legacyPath, "")
	if err != nil {
		t.Fatal(err)
	}
	if store.AdminKey != "legacy-key" {
		t.Fatalf("AdminKey = %q, want migrated key", store.AdminKey)
	}
	if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
		t.Fatalf("legacy secrets file still exists, stat error = %v", err)
	}
}

func TestLoadEnvironmentKeyOverridesJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	if err := os.WriteFile(path, []byte(`{"adminkey":"old-key","admin_token":"local-token"}`), 0600); err != nil {
		t.Fatal(err)
	}

	store, err := Load(path, "", "new-key")
	if err != nil {
		t.Fatal(err)
	}
	if store.AdminKey != "new-key" || store.AdminToken != "local-token" {
		t.Fatal("Load() did not override the key while preserving the local admin token")
	}
}

func TestLoadEnvironmentAdminTokenOverridesJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	if err := os.WriteFile(path, []byte(`{"adminkey":"key","admin_token":"old-token"}`), 0600); err != nil {
		t.Fatal(err)
	}

	store, err := Load(path, "", "key", "new-token")
	if err != nil {
		t.Fatal(err)
	}
	if store.AdminKey != "key" || store.AdminToken != "new-token" {
		t.Fatal("Load() did not apply the environment admin token")
	}
}

func TestLoadRejectsMalformedSecretsJSON(t *testing.T) {
	for _, contents := range []string{
		`{`,
		`{"adminkey":"key","admin_token":"token","unknown":true}`,
		`{"adminkey":"key","admin_token":"token"} {}`,
	} {
		t.Run(strings.ReplaceAll(contents, "/", "_"), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "secrets.json")
			if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path, "", ""); err == nil {
				t.Fatal("Load() succeeded for malformed secrets JSON")
			}
		})
	}
}

func TestLoadCreatesJSONThenReportsMissingAdminKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "secrets.json")
	if _, err := Load(path, "", ""); err == nil {
		t.Fatal("Load() succeeded without an APISIX admin key")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("secrets JSON was not created: %v", err)
	}
	var store Store
	if err := json.Unmarshal(data, &store); err != nil {
		t.Fatalf("decode created secrets JSON: %v", err)
	}
	if store.AdminToken == "" {
		t.Fatal("created secrets JSON is missing its local admin token")
	}
}

func TestLoadConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "secrets.json")

	const callers = 32
	start := make(chan struct{})
	results := make(chan Store, callers)
	errors := make(chan error, callers)
	var wg sync.WaitGroup

	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			store, err := Load(path, "", "test-admin-key")
			if err != nil {
				errors <- err
				return
			}
			results <- store
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	close(errors)

	for err := range errors {
		t.Fatalf("concurrent Load() error = %v", err)
	}

	var first Store
	count := 0
	for store := range results {
		if count == 0 {
			first = store
		} else if store != first {
			t.Fatalf("concurrent Load() returned inconsistent stores: first %+v, got %+v", first, store)
		}
		count++
	}
	if count != callers {
		t.Fatalf("concurrent Load() returned %d stores, want %d", count, callers)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored Store
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if stored != first {
		t.Fatalf("stored secrets %+v differ from concurrent Load() result %+v", stored, first)
	}
}
