package datastore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAddKeyStoresAndCounts(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}

	count, err := 	s.AddKey("app", "testuser", "color", "blue", "")
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("first add count = %d, want 1", count)
	}

	count, err = 	s.AddKey("app", "testuser", "color", "red", "")
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("second add count = %d, want 2", count)
	}

	other, err := 	s.AddKey("app", "testuser", "name", "app", "")
	if err != nil {
		t.Fatal(err)
	}
	if other != 1 {
		t.Fatalf("different key count = %d, want 1", other)
	}
}

func TestAddKeyRejectsEmptyInputs(t *testing.T) {
	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range []struct {
		datastore, key, value string
	}{
		{"", "k", "v"},
		{"app", "", "v"},
		{"app", "k", ""},
	} {
		if _, err := s.AddKey(call.datastore, "testuser", call.key, call.value, ""); err == nil {
			t.Fatalf("AddKey(%q,%q,%q) expected error", call.datastore, call.key, call.value)
		}
	}
}

func TestDeleteKeyRemovesMatches(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = 	s.AddKey("app", "testuser", "color", "blue", "")
	_, _ = 	s.AddKey("app", "testuser", "color", "red", "")
	_, _ = 	s.AddKey("app", "testuser", "name", "app", "")

	deleted, err := s.DeleteKey("app", "testuser", "color")
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 2 {
		t.Fatalf("deleted = %d, want 2", deleted)
	}

	matches, err := s.GetKey("app", "testuser", "color")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("expected no color records, got %d", len(matches))
	}

	matches, err = s.GetKey("app", "testuser", "name")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].Value != "app" {
		t.Fatalf("unexpected name records: %v", matches)
	}
}

func TestDeleteIDRemovesMatch(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = s.AddKey("app", "testuser", "color", "blue", "id-1")
	_, _ = s.AddKey("app", "testuser", "color", "red", "id-2")

	deleted, err := s.DeleteID("app", "testuser", "id-1")
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1", deleted)
	}

	matches, err := s.GetKey("app", "testuser", "color")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].ID != "id-2" {
		t.Fatalf("unexpected remaining records: %v", matches)
	}

	deleted, err = s.DeleteID("app", "testuser", "missing")
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 0 {
		t.Fatalf("deleting missing id = %d, want 0", deleted)
	}
}

func TestUpdateKeyChangesValue(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = 	s.AddKey("app", "testuser", "color", "blue", "")
	_, _ = 	s.AddKey("app", "testuser", "name", "app", "")

	updated, err := s.UpdateKey("app", "testuser", "color", "green")
	if err != nil {
		t.Fatal(err)
	}
	if updated != 1 {
		t.Fatalf("updated = %d, want 1", updated)
	}

	matches, err := s.GetKey("app", "testuser", "color")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].Value != "green" {
		t.Fatalf("expected updated value green, got %v", matches)
	}

	updated, err = s.UpdateKey("app", "testuser", "missing", "x")
	if err != nil {
		t.Fatal(err)
	}
	if updated != 0 {
		t.Fatalf("updated missing key = %d, want 0", updated)
	}
}

func TestDeleteKeyMissingDatastore(t *testing.T) {
	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := s.DeleteKey("nonexistent", "testuser", "key")
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 0 {
		t.Fatalf("deleted = %d, want 0", deleted)
	}
}

func TestGetDatastore(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}

	_, _ = 	s.AddKey("app", "testuser", "color", "blue", "")
	_, _ = 	s.AddKey("app", "testuser", "name", "app", "")
	_, _ = s.AddKey("other", "testuser", "color", "green", "")

	records, err := s.GetDatastore("app", "testuser")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("expected 2 records, got %d", len(records))
	}

	keys := map[string]string{}
	for _, r := range records {
		keys[r.Key] = r.Value
	}
	if keys["color"] != "blue" || keys["name"] != "app" {
		t.Fatalf("unexpected records: %v", records)
	}

	empty, err := s.GetDatastore("nonexistent", "testuser")
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("expected empty datastore, got %d records", len(empty))
	}
}

func TestGetDatastoreRequiresName(t *testing.T) {
	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetDatastore("", "testuser"); err == nil {
		t.Fatal("GetDatastore() with empty name expected error")
	}
}

func TestAddKeyGeneratesUniqueIDs(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}

	_, err = 	s.AddKey("app", "testuser", "color", "blue", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = 	s.AddKey("app", "testuser", "color", "red", "")
	if err != nil {
		t.Fatal(err)
	}

	records, err := s.GetDatastore("app", "testuser")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("expected 2 records, got %d", len(records))
	}
	if records[0].ID == records[1].ID {
		t.Fatal("expected unique IDs for two records")
	}
	if records[0].ID == "" || records[1].ID == "" {
		t.Fatal("record ID must not be empty")
	}
	if records[0].AddedAt.IsZero() || records[1].AddedAt.IsZero() {
		t.Fatal("added_at must not be zero")
	}
}

func TestGetKeyReturnsAddedAt(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = 	s.AddKey("app", "testuser", "color", "blue", "")
	if err != nil {
		t.Fatal(err)
	}

	matches, err := s.GetKey("app", "testuser", "color")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 {
		t.Fatalf("expected 1 record, got %d", len(matches))
	}
	if matches[0].Value != "blue" {
		t.Fatalf("value = %q, want blue", matches[0].Value)
	}
	if matches[0].AddedAt.IsZero() {
		t.Fatal("added_at is zero")
	}

	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	_, err = os.Stat(filepath.Join(dir, "app.json"))
	if err != nil {
		t.Fatalf("datastore file missing: %v", err)
	}
}

func TestGetDatastoreGeneratesMissingIDs(t *testing.T) {
	dir := t.TempDir()

	// Write a legacy datastore file with records missing IDs.
	raw := []byte(`{
	  "datastore": "legacy",
	  "records": [
	    {"key": "color", "value": "blue", "added_at": "2026-01-01T00:00:00Z"},
	    {"key": "name", "value": "app", "added_at": "2026-01-02T00:00:00Z"}
	  ]
	}`)
	if err := os.WriteFile(filepath.Join(dir, "legacy.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}

	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}

	records, err := s.GetDatastore("legacy", "testuser")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("expected 2 records, got %d", len(records))
	}
	for _, r := range records {
		if r.ID == "" {
			t.Fatal("record ID was not generated")
		}
	}
	if records[0].ID == records[1].ID {
		t.Fatal("expected unique IDs for legacy records")
	}

	// Verify the file was persisted with IDs.
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "legacy.json"))
	if err != nil {
		t.Fatal(err)
	}
	var persisted datastoreFile
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if len(persisted.Records) != 2 {
		t.Fatalf("expected 2 persisted records, got %d", len(persisted.Records))
	}
	for _, r := range persisted.Records {
		if r.ID == "" {
			t.Fatal("persisted record missing ID")
		}
	}
}

func TestGetKeyGeneratesMissingIDs(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(`{
	  "datastore": "legacy",
	  "records": [
	    {"key": "color", "value": "blue"}
	  ]
	}`)
	if err := os.WriteFile(filepath.Join(dir, "legacy.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}

	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}

	matches, err := s.GetKey("legacy", "testuser", "color")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].ID == "" {
		t.Fatal("expected record with generated ID")
	}
}

func TestGetKeysReturnsUniqueKeys(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}

	_, _ = 	s.AddKey("app", "testuser", "color", "blue", "")
	_, _ = 	s.AddKey("app", "testuser", "color", "red", "")
	_, _ = 	s.AddKey("app", "testuser", "name", "app", "")
	_, _ = s.AddKey("other", "testuser", "color", "green", "")

	keys, err := s.GetKeys("app", "testuser")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 {
		t.Fatalf("expected 2 unique keys, got %d: %v", len(keys), keys)
	}
	seen := map[string]bool{}
	for _, k := range keys {
		if seen[k] {
			t.Fatalf("duplicate key %q in result", k)
		}
		seen[k] = true
	}
	if !seen["color"] || !seen["name"] {
		t.Fatalf("unexpected keys: %v", keys)
	}

	keys, err = s.GetKeys("nonexistent", "testuser")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 0 {
		t.Fatalf("expected empty keys for missing datastore, got %v", keys)
	}
}

func TestGetKeysRequiresName(t *testing.T) {
	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetKeys("", "testuser"); err == nil {
		t.Fatal("GetKeys() with empty name expected error")
	}
}

func TestSetupDatastoreStoresRules(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}

	rules := Rules{KeyUnique: true, ValueUnique: false, KeyValueUnique: true}
	if err := s.SetupDatastore("app", "testuser", rules); err != nil {
		t.Fatal(err)
	}

	got, err := s.GetRules("app", "testuser")
	if err != nil {
		t.Fatal(err)
	}
	if got.KeyUnique != true || got.ValueUnique != false || got.KeyValueUnique != true {
		t.Fatalf("rules = %+v, want key_unique=true, value_unique=false, key_value_unique=true", got)
	}
}

func TestSetupDatastoreRequiresName(t *testing.T) {
	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetupDatastore("", "testuser", Rules{}); err == nil {
		t.Fatal("SetupDatastore() with empty name expected error")
	}
}

func TestAddKeyRejectsDuplicateKey(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetupDatastore("app", "testuser", Rules{KeyUnique: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := 	s.AddKey("app", "testuser", "color", "blue", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := 	s.AddKey("app", "testuser", "color", "red", ""); err != ErrKeyAlreadyExists {
		t.Fatalf("expected ErrKeyAlreadyExists, got %v", err)
	}
}

func TestAddKeyRejectsDuplicateValue(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetupDatastore("app", "testuser", Rules{ValueUnique: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := 	s.AddKey("app", "testuser", "color", "blue", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddKey("app", "testuser", "name", "blue", ""); err != ErrValueAlreadyExists {
		t.Fatalf("expected ErrValueAlreadyExists, got %v", err)
	}
}

func TestAddKeyRejectsDuplicateKeyValue(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetupDatastore("app", "testuser", Rules{KeyValueUnique: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := 	s.AddKey("app", "testuser", "color", "blue", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := 	s.AddKey("app", "testuser", "color", "blue", ""); err != ErrKeyValueAlreadyExists {
		t.Fatalf("expected ErrKeyValueAlreadyExists, got %v", err)
	}
}

func TestAddKeyAllowsWhenRulesNotSet(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := 	s.AddKey("app", "testuser", "color", "blue", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := 	s.AddKey("app", "testuser", "color", "red", ""); err != nil {
		t.Fatalf("expected no error without uniqueness rules, got %v", err)
	}
}

func TestAddKeyAllowsDifferentKeySameValue(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetupDatastore("app", "testuser", Rules{KeyUnique: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddKey("app", "testuser", "color", "blue", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddKey("app", "testuser", "name", "blue", ""); err != nil {
		t.Fatalf("expected no error: different key, same value allowed when only key_unique set, got %v", err)
	}
}

func TestAddKeyCreatesRecordWithProvidedID(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Provided id not found -> create new record with that id
	_, err = s.AddKey("app", "testuser", "color", "blue", "myid-1")
	if err != nil {
		t.Fatalf("expected no error when id not found, got %v", err)
	}
	matches, err := s.GetKey("app", "testuser", "color")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].ID != "myid-1" || matches[0].Value != "blue" {
		t.Fatalf("expected record with id=myid-1, got %v", matches)
	}
}

func TestAddKeyUpdatesExistingIDPreservesAddedAt(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.AddKey("app", "testuser", "color", "blue", "myid-2")
	if err != nil {
		t.Fatal(err)
	}
	matches, err := s.GetKey("app", "testuser", "color")
	if err != nil {
		t.Fatal(err)
	}
	originalAddedAt := matches[0].AddedAt

	_, err = s.AddKey("app", "testuser", "color", "green", "myid-2")
	if err != nil {
		t.Fatal(err)
	}
	matches, err = s.GetKey("app", "testuser", "color")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].ID != "myid-2" || matches[0].Value != "green" {
		t.Fatalf("expected updated record id=myid-2 value=green, got %v", matches)
	}
	if !matches[0].AddedAt.Equal(originalAddedAt) {
		t.Fatalf("expected added_at to be preserved, got %v want %v", matches[0].AddedAt, originalAddedAt)
	}
}

func TestAddKeyRejectsIDForDifferentKey(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.AddKey("app", "testuser", "color", "blue", "myid-3")
	if err != nil {
		t.Fatal(err)
	}
	// Same id, different key -> error
	if _, err := s.AddKey("app", "testuser", "name", "red", "myid-3"); err == nil {
		t.Fatalf("expected error when id exists for different key")
	}
}

func TestAccessControlFirstAccessGrantsReadWrite(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}

	// First access by alice: she gets added to read+write
	if _, err := s.AddKey("app", "alice", "color", "blue", ""); err != nil {
		t.Fatalf("first add by alice: %v", err)
	}

	// alice can read (she's in read list)
	if _, err := s.GetDatastore("app", "alice"); err != nil {
		t.Fatalf("alice read access denied: %v", err)
	}

	// alice can write
	if _, err := s.AddKey("app", "alice", "name", "app", ""); err != nil {
		t.Fatalf("alice write access denied: %v", err)
	}

	// bob is denied (lists are now non-empty, alice owns access)
	if _, err := s.GetDatastore("app", "bob"); err == nil {
		t.Fatal("bob read access should be denied (lists non-empty)")
	}
	if _, err := s.AddKey("app", "bob", "name", "app", ""); err == nil {
		t.Fatal("bob write access should be denied (lists non-empty)")
	}
}

func TestAccessControlDeniedWhenListsNonEmpty(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(`{
	  "datastore": "restricted",
	  "read": ["alice"],
	  "write": ["alice"],
	  "records": []
	}`)
	if err := os.WriteFile(filepath.Join(dir, "restricted.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}

	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}

	// alice can read and write
	if _, err := s.GetDatastore("restricted", "alice"); err != nil {
		t.Fatalf("alice read access denied: %v", err)
	}
	if _, err := s.AddKey("restricted", "alice", "color", "blue", ""); err != nil {
		t.Fatalf("alice write access denied: %v", err)
	}

	// bob cannot read (not in read list)
	if _, err := s.GetDatastore("restricted", "bob"); err == nil {
		t.Fatal("bob read access should be denied")
	}

	// bob cannot write (not in write list)
	if _, err := s.AddKey("restricted", "bob", "color", "red", ""); err == nil {
		t.Fatal("bob write access should be denied")
	}

	// bob cannot delete
	if _, err := s.DeleteKey("restricted", "bob", "color"); err == nil {
		t.Fatal("bob delete access should be denied")
	}

	// bob cannot update
	if _, err := s.UpdateKey("restricted", "bob", "color", "green"); err == nil {
		t.Fatal("bob update access should be denied")
	}

	// bob cannot setup rules
	if err := s.SetupDatastore("restricted", "bob", Rules{KeyUnique: true}); err == nil {
		t.Fatal("bob setup access should be denied")
	}
}

func TestAccessControlDeniedGetRulesAndKeys(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(`{
	  "datastore": "restricted",
	  "read": ["alice"],
	  "write": ["alice"],
	  "rules": {"key_unique": true},
	  "records": [{"key": "color", "value": "blue"}]
	}`)
	if err := os.WriteFile(filepath.Join(dir, "restricted.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}

	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}

	// alice can read rules and keys
	if _, err := s.GetRules("restricted", "alice"); err != nil {
		t.Fatalf("alice get rules denied: %v", err)
	}
	if _, err := s.GetKeys("restricted", "alice"); err != nil {
		t.Fatalf("alice get keys denied: %v", err)
	}

	// bob cannot read rules or keys
	if _, err := s.GetRules("restricted", "bob"); err == nil {
		t.Fatal("bob get rules should be denied")
	}
	if _, err := s.GetKeys("restricted", "bob"); err == nil {
		t.Fatal("bob get keys should be denied")
	}
}

func TestAccessControlGetKeyDenied(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(`{
	  "datastore": "restricted",
	  "read": ["alice"],
	  "write": ["alice"],
	  "records": [{"key": "color", "value": "blue"}]
	}`)
	if err := os.WriteFile(filepath.Join(dir, "restricted.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}

	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}

	// alice can read the key
	if _, err := s.GetKey("restricted", "alice", "color"); err != nil {
		t.Fatalf("alice get key denied: %v", err)
	}

	// bob cannot read the key
	if _, err := s.GetKey("restricted", "bob", "color"); err == nil {
		t.Fatal("bob get key should be denied")
	}
}
