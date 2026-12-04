package datastore

import (
	"path/filepath"
	"testing"
	"time"
)

func TestSQLServiceAddGetDeleteRoundTrip(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	s, err := NewSQLService(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	count, err := s.AddKey("app", "alice", "color", "blue", "")
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}

	count, err = s.AddKey("app", "alice", "color", "red", "")
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("count = %d, want 2", count)
	}

	matches, err := s.GetKey("app", "alice", "color")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(matches))
	}

	deleted, err := s.DeleteKey("app", "alice", "color")
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 2 {
		t.Fatalf("deleted = %d, want 2", deleted)
	}

	matches, err = s.GetKey("app", "alice", "color")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("expected 0 matches after delete, got %d", len(matches))
	}
}

func TestSQLServicePreservesOriginalID(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	s, err := NewSQLService(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	originalID := "myid-1"
	if _, err := s.AddKey("app", "alice", "color", "blue", originalID); err != nil {
		t.Fatal(err)
	}
	matches, err := s.GetKey("app", "alice", "color")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].ID != originalID {
		t.Fatalf("expected id=%s, got %v", originalID, matches)
	}
	// Updating by id preserves the original added_at.
	originalAddedAt := matches[0].AddedAt
	if _, err := s.AddKey("app", "alice", "color", "green", originalID); err != nil {
		t.Fatal(err)
	}
	matches, err = s.GetKey("app", "alice", "color")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].ID != originalID || matches[0].Value != "green" {
		t.Fatalf("expected updated record id=%s value=green, got %v", originalID, matches)
	}
	if !matches[0].AddedAt.Equal(originalAddedAt) {
		t.Fatalf("expected added_at preserved, got %v want %v", matches[0].AddedAt, originalAddedAt)
	}
}

func TestSQLServiceUniquenessEnforcement(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	s, err := NewSQLService(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SetupDatastore("app", "alice", Rules{ValueUnique: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddKey("app", "alice", "color", "blue", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddKey("app", "alice", "name", "blue", ""); err != ErrValueAlreadyExists {
		t.Fatalf("expected ErrValueAlreadyExists, got %v", err)
	}
}

func TestSQLServiceAccessControl(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	s, err := NewSQLService(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.UpdateAccess("app", []string{"alice"}, []string{"alice"}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.GetDatastore("app", "alice"); err != nil {
		t.Fatalf("alice read denied: %v", err)
	}
	// All authenticated users have access by default.
	if _, err := s.GetDatastore("app", "bob"); err != nil {
		t.Fatalf("bob read should be granted: %v", err)
	}
	if _, err := s.AddKey("app", "bob", "color", "red", ""); err != nil {
		t.Fatalf("bob write should be granted: %v", err)
	}
}

func TestSQLServiceGetKeysShared(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	s, err := NewSQLService(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	// alice owns list1 and list2; bob owns list1; alice shares list2 with bob.
	if _, err := s.AddKey("app", "alice", "list1", "a", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddKey("app", "alice", "list2", "b", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddKey("app", "bob", "list1", "c", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.ShareKey("app", "alice", "list2", "bob", true, false); err != nil {
		t.Fatal(err)
	}

	aliceKeys, err := s.GetKeys("app", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !setsEqual(aliceKeys, []string{"list1", "list2"}) {
		t.Fatalf("alice keys = %v, want [list1 list2]", aliceKeys)
	}

	// bob sees his owned list1 bare, and alice's shared list2 as "alice/list2".
	bobKeys, err := s.GetKeys("app", "bob")
	if err != nil {
		t.Fatal(err)
	}
	if !setsEqual(bobKeys, []string{"list1", "alice/list2"}) {
		t.Fatalf("bob keys = %v, want [list1 alice/list2]", bobKeys)
	}

	// charlie sees nothing (no access).
	charlieKeys, err := s.GetKeys("app", "charlie")
	if err != nil {
		t.Fatal(err)
	}
	if len(charlieKeys) != 0 {
		t.Fatalf("charlie keys = %v, want []", charlieKeys)
	}
}

func TestSQLServiceGetKeysGranted(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	s, err := NewSQLService(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	// alice owns list1
	if _, err := s.AddKey("app", "alice", "list1", "a", ""); err != nil {
		t.Fatal(err)
	}
	// bob owns list2
	if _, err := s.AddKey("app", "bob", "list2", "b", ""); err != nil {
		t.Fatal(err)
	}
	// alice grants bob access to list1 (alice is owner in record_access)
	if err := s.ShareKey("app", "alice", "list1", "bob", true, false); err != nil {
		t.Fatal(err)
	}
	// bob grants alice access to list2 (bob is owner in record_access)
	if err := s.ShareKey("app", "bob", "list2", "alice", true, false); err != nil {
		t.Fatal(err)
	}

	// alice should see list1 (owned) and bob/list2 (shared with her by bob)
	aliceKeys, err := s.GetKeys("app", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !setsEqual(aliceKeys, []string{"list1", "bob/list2"}) {
		t.Fatalf("alice keys = %v, want [list1 bob/list2]", aliceKeys)
	}

	// bob should see list2 (owned) and alice/list1 (shared with him by alice)
	bobKeys, err := s.GetKeys("app", "bob")
	if err != nil {
		t.Fatal(err)
	}
	if !setsEqual(bobKeys, []string{"list2", "alice/list1"}) {
		t.Fatalf("bob keys = %v, want [list2 alice/list1]", bobKeys)
	}
}

func TestSQLServiceGetKeysGrantedNotOwner(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	s, err := NewSQLService(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	// alice exists (add a dummy key to create the user)
	if _, err := s.AddKey("app", "alice", "dummy", "x", ""); err != nil {
		t.Fatal(err)
	}
	// charlie owns list3
	if _, err := s.AddKey("app", "charlie", "list3", "c", ""); err != nil {
		t.Fatal(err)
	}
	// alice grants bob access to list3 (alice is owner in record_access but doesn't own list3)
	if err := s.ShareKey("app", "alice", "list3", "bob", true, false); err != nil {
		t.Fatal(err)
	}

	// alice should see dummy (owned) and list3 (she granted access to it, so she's owner in record_access)
	aliceKeys, err := s.GetKeys("app", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !setsEqual(aliceKeys, []string{"dummy", "list3"}) {
		t.Fatalf("alice keys = %v, want [dummy list3]", aliceKeys)
	}

	// bob should see alice/list3 (shared with him by alice, who is the granter)
	bobKeys, err := s.GetKeys("app", "bob")
	if err != nil {
		t.Fatal(err)
	}
	if !setsEqual(bobKeys, []string{"alice/list3"}) {
		t.Fatalf("bob keys = %v, want [alice/list3]", bobKeys)
	}

	// charlie should see list3 (owned)
	charlieKeys, err := s.GetKeys("app", "charlie")
	if err != nil {
		t.Fatal(err)
	}
	if !setsEqual(charlieKeys, []string{"list3"}) {
		t.Fatalf("charlie keys = %v, want [list3]", charlieKeys)
	}
}

func TestSQLServiceAddKeySharedWritesUnderOwner(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	s, err := NewSQLService(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	// alice owns list "mylist"
	if _, err := s.AddKey("app", "alice", "mylist", `{"text":"alice item"}`, ""); err != nil {
		t.Fatal(err)
	}
	// alice grants bob read+write access to "mylist"
	if err := s.ShareKey("app", "alice", "mylist", "bob", true, true); err != nil {
		t.Fatal(err)
	}

	// bob adds using the plain key (grant path)
	if _, err := s.AddKey("app", "bob", "mylist", `{"text":"bob plain"}`, ""); err != nil {
		t.Fatal(err)
	}
	// bob adds using the shared-key format "alice/mylist" (parseSharedKey path)
	if _, err := s.AddKey("app", "bob", "alice/mylist", `{"text":"bob shared"}`, ""); err != nil {
		t.Fatal(err)
	}

	// all records must be stored under alice (owner) with the original list name "mylist"
	matches, err := s.GetKey("app", "alice", "mylist")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 3 {
		t.Fatalf("expected 3 records under alice's mylist, got %d", len(matches))
	}

	// bob (grantee with read) can read them back under the original list name
	bobMatches, err := s.GetKey("app", "bob", "mylist")
	if err != nil {
		t.Fatal(err)
	}
	if len(bobMatches) != 3 {
		t.Fatalf("expected bob to read 3 records under mylist, got %d", len(bobMatches))
	}

	// confirm the stored owner is alice's user id (not bob's)
	var aliceID, bobID string
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow("SELECT id FROM users WHERE username = ?", "alice").Scan(&aliceID); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.QueryRow("SELECT id FROM users WHERE username = ?", "bob").Scan(&bobID); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, m := range matches {
		if m.Owner != aliceID {
			t.Fatalf("record id=%s key=%s owner=%s, want owner=alice(%s)", m.ID, m.Key, m.Owner, aliceID)
		}
		if m.Owner == bobID {
			t.Fatalf("record id=%s was stored under bob, want under alice", m.ID)
		}
	}
}

func setsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := make(map[string]bool, len(a))
	for _, x := range a {
		m[x] = true
	}
	for _, x := range b {
		if !m[x] {
			return false
		}
	}
	return true
}

func TestSQLServiceSubscribePublish(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	s, err := NewSQLService(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	ch := s.Subscribe()
	defer s.Unsubscribe(ch)

	if _, err := s.AddKey("app", "alice", "color", "blue", ""); err != nil {
		t.Fatal(err)
	}

	select {
	case event := <-ch:
		if event.Action != "add" || event.Key != "color" {
			t.Fatalf("unexpected event: %+v", event)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for add event")
	}
}
