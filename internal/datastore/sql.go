package datastore

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

type SQLService struct {
	db          *sql.DB
	logRequests atomic.Bool
	logResponse atomic.Bool

	subscribers map[chan Event]struct{}
	subMu       sync.RWMutex
}

func NewSQLService(dataSourceName string) (*SQLService, error) {
	db, err := sql.Open("sqlite", dataSourceName)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, fmt.Errorf("set WAL mode: %w", err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}
	s := &SQLService{db: db, subscribers: make(map[chan Event]struct{})}
	if err := s.createSchema(); err != nil {
		db.Close()
		return nil, fmt.Errorf("create schema: %w", err)
	}
	return s, nil
}

func (s *SQLService) createSchema() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS users (id TEXT PRIMARY KEY, username TEXT UNIQUE NOT NULL, password_hash TEXT NOT NULL DEFAULT '', created_at TIMESTAMPTZ NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS datastores (id TEXT PRIMARY KEY, name TEXT UNIQUE NOT NULL, created_at TIMESTAMPTZ NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS records (id TEXT PRIMARY KEY, datastore_id TEXT NOT NULL REFERENCES datastores(id) ON DELETE CASCADE, user_id TEXT REFERENCES users(id) ON DELETE CASCADE, key TEXT NOT NULL, value TEXT NOT NULL, added_at TIMESTAMPTZ NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS datastore_rules (datastore_id TEXT PRIMARY KEY REFERENCES datastores(id) ON DELETE CASCADE, key_unique BOOLEAN NOT NULL DEFAULT false, value_unique BOOLEAN NOT NULL DEFAULT false, key_value_unique BOOLEAN NOT NULL DEFAULT false)`,
		`CREATE TABLE IF NOT EXISTS record_access (datastore_id TEXT NOT NULL REFERENCES datastores(id) ON DELETE CASCADE, key TEXT NOT NULL, owner_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, grantee_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, can_read BOOLEAN NOT NULL DEFAULT false, can_write BOOLEAN NOT NULL DEFAULT false, PRIMARY KEY (datastore_id, key, grantee_user_id))`,
		`CREATE TABLE IF NOT EXISTS audit_log (id TEXT PRIMARY KEY, action TEXT NOT NULL, datastore TEXT, key TEXT, user_id TEXT REFERENCES users(id) ON DELETE SET NULL, created_at TIMESTAMPTZ NOT NULL, details TEXT)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_log_created_at ON audit_log (created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_log_action ON audit_log (action)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_log_datastore ON audit_log (datastore)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("create schema: %w", err)
		}
	}
	return nil
}

func newRecordID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate record id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func mustNewID() string {
	id, err := newRecordID()
	if err != nil {
		panic(err)
	}
	return id
}

func (s *SQLService) SetLogRequests(enabled bool) { s.logRequests.Store(enabled) }
func (s *SQLService) IsLogRequests() bool         { return s.logRequests.Load() }
func sanitizeIdent(s string) string {
	var b []byte
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
			b = append(b, byte(c))
		} else {
			b = append(b, '_')
		}
	}
	return string(b)
}

func (s *SQLService) SetLogResponse(enabled bool) { s.logResponse.Store(enabled) }
func (s *SQLService) IsLogResponse() bool         { return s.logResponse.Load() }

func (s *SQLService) logJSON(action string, fields ...any) {
	if !s.IsLogRequests() {
		return
	}
	entry := map[string]any{"action": action}
	for i := 0; i+1 < len(fields); i += 2 {
		key, ok := fields[i].(string)
		if !ok {
			continue
		}
		entry[key] = fields[i+1]
	}
	b, err := json.Marshal(entry)
	if err != nil {
		log.Printf("datastore log marshal error: %v", err)
		return
	}
	log.Println(string(b))
}

func (s *SQLService) auditLog(tx *sql.Tx, action, datastore, key, userID string, details map[string]any) {
	id := mustNewID()
	var detailBytes []byte
	if len(details) > 0 {
		var err error
		detailBytes, err = json.Marshal(details)
		if err != nil {
			log.Printf("audit log marshal error: %v", err)
			return
		}
	}
	_, err := tx.Exec("INSERT INTO audit_log (id, action, datastore, key, user_id, created_at, details) VALUES (?, ?, ?, ?, ?, ?, ?)", id, action, datastore, key, userID, time.Now().UTC(), string(detailBytes))
	if err != nil {
		log.Printf("audit log insert error: %v", err)
	}
}

func (s *SQLService) InvalidateCache() {}

func (s *SQLService) Flush() error { return nil }

func (s *SQLService) getOrCreateUser(tx *sql.Tx, loginName string) (string, error) {
	var id string
	err := tx.QueryRow("SELECT id FROM users WHERE username = ?", loginName).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	id = mustNewID()
	_, err = tx.Exec("INSERT INTO users (id, username, password_hash, created_at) VALUES (?, ?, '', ?)", id, loginName, time.Now().UTC())
	if err != nil {
		return "", fmt.Errorf("insert user: %w", err)
	}
	return id, nil
}

func (s *SQLService) getOrCreateDatastore(tx *sql.Tx, name string) (string, error) {
	var id string
	err := tx.QueryRow("SELECT id FROM datastores WHERE name = ?", name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	id = mustNewID()
	_, err = tx.Exec("INSERT INTO datastores (id, name, created_at) VALUES (?, ?, ?)", id, name, time.Now().UTC())
	if err != nil {
		return "", fmt.Errorf("insert datastore: %w", err)
	}
	return id, nil
}

func (s *SQLService) getDatastoreID(tx *sql.Tx, name string) (string, bool, error) {
	var id string
	err := tx.QueryRow("SELECT id FROM datastores WHERE name = ?", name).Scan(&id)
	if err == nil {
		return id, true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return "", false, err
}

func (s *SQLService) getUserID(tx *sql.Tx, loginName string) (string, bool, error) {
	var id string
	err := tx.QueryRow("SELECT id FROM users WHERE username = ?", loginName).Scan(&id)
	if err == nil {
		return id, true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return "", false, err
}

func parseSharedKey(key string) (owner, actualKey string, ok bool) {
	idx := strings.Index(key, "/")
	if idx <= 0 || idx == len(key)-1 {
		return "", "", false
	}
	return key[:idx], key[idx+1:], true
}

func (s *SQLService) AddKey(datastore, loginName, key, value, id string) (int, error) {
	if datastore == "" || loginName == "" || key == "" || value == "" {
		return 0, errors.New("datastore, loginName, key, and value are required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	datastoreID, err := s.getOrCreateDatastore(tx, datastore)
	if err != nil {
		return 0, err
	}
	userID, err := s.getOrCreateUser(tx, loginName)
	if err != nil {
		return 0, err
	}

	// Resolve shared key: if key is in format "owner/key", check if user has write access
	// and use the owner's user_id for the write
	resolvedUserID := userID
	resolvedKey := key
	if owner, actualKey, ok := parseSharedKey(key); ok {
		ownerID, ok, err := s.getUserID(tx, owner)
		if err != nil {
			return 0, err
		}
		if ok {
			// Check if loginName has write access to owner's key
			var canWrite bool
			err := tx.QueryRow(`
				SELECT 1 FROM record_access
				WHERE datastore_id = ? AND key = ? AND owner_user_id = ? AND grantee_user_id = ? AND can_write = 1
			`, datastoreID, actualKey, ownerID, userID).Scan(&canWrite)
			if err == nil && canWrite {
				resolvedUserID = ownerID
				resolvedKey = actualKey
			}
		}
	} else {
		// Also check if plain key matches a shared key user has write access to
		var ownerID string
		err := tx.QueryRow(`
			SELECT u.id FROM record_access ra
			JOIN users u ON u.id = ra.owner_user_id
			WHERE ra.datastore_id = ? AND ra.key = ? AND ra.grantee_user_id = ? AND ra.can_write = 1
			LIMIT 1
		`, datastoreID, key, userID).Scan(&ownerID)
		if err == nil && ownerID != "" {
			resolvedUserID = ownerID
			// resolvedKey stays as key
		}
	}

	var rules Rules
	row := tx.QueryRow("SELECT key_unique, value_unique, key_value_unique FROM datastore_rules WHERE datastore_id = ?", datastoreID)
	if err := row.Scan(&rules.KeyUnique, &rules.ValueUnique, &rules.KeyValueUnique); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}

	var skipID string
	var found bool
	if id != "" {
		var existingKey string
		err := tx.QueryRow("SELECT id, key FROM records WHERE id = ?", id).Scan(&skipID, &existingKey)
		if err == nil {
			found = true
			if existingKey != resolvedKey {
				return 0, errors.New("id exists for a different key")
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}

	// uniqueness check
	if rules.KeyUnique {
		q := "SELECT COUNT(*) FROM records WHERE datastore_id = ? AND key = ?"
		args := []any{datastoreID, resolvedKey}
		if skipID != "" {
			q += " AND id <> ?"
			args = append(args, skipID)
		}
		var n int
		if err := tx.QueryRow(q, args...).Scan(&n); err != nil {
			return 0, err
		}
		if n > 0 {
			return 0, ErrKeyAlreadyExists
		}
	}
	if rules.ValueUnique {
		q := "SELECT COUNT(*) FROM records WHERE datastore_id = ? AND value = ?"
		args := []any{datastoreID, value}
		if skipID != "" {
			q += " AND id <> ?"
			args = append(args, skipID)
		}
		var n int
		if err := tx.QueryRow(q, args...).Scan(&n); err != nil {
			return 0, err
		}
		if n > 0 {
			return 0, ErrValueAlreadyExists
		}
	}
	if rules.KeyValueUnique {
		q := "SELECT COUNT(*) FROM records WHERE datastore_id = ? AND key = ? AND value = ?"
		args := []any{datastoreID, resolvedKey, value}
		if skipID != "" {
			q += " AND id <> ?"
			args = append(args, skipID)
		}
		var n int
		if err := tx.QueryRow(q, args...).Scan(&n); err != nil {
			return 0, err
		}
		if n > 0 {
			return 0, ErrKeyValueAlreadyExists
		}
	}

	now := time.Now().UTC()
	if found {
		if _, err := tx.Exec("UPDATE records SET value = ? WHERE id = ?", value, id); err != nil {
			return 0, err
		}
	} else {
		if id == "" {
			id, err = newRecordID()
			if err != nil {
				return 0, err
			}
		}
		if _, err := tx.Exec("INSERT INTO records (id, datastore_id, user_id, key, value, added_at) VALUES (?, ?, ?, ?, ?, ?)", id, datastoreID, resolvedUserID, resolvedKey, value, now); err != nil {
			return 0, err
		}
	}

	s.auditLog(tx, "add", datastore, key, userID, map[string]any{"id": id, "value": value})

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit transaction: %w", err)
	}

	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM records WHERE datastore_id = ? AND key = ?", datastoreID, key).Scan(&count); err != nil {
		return 0, err
	}

	addedAt := now
	if found {
		var t time.Time
		if err := s.db.QueryRow("SELECT added_at FROM records WHERE id = ?", id).Scan(&t); err == nil {
			addedAt = t
		}
	}
	s.logJSON("add", "datastore", datastore, "key", key, "value", value, "id", id)
	s.publish(Event{Action: "add", Datastore: datastore, Key: key, Value: value, ID: id, Owner: loginName, AddedAt: addedAt})
	return count, nil
}

func (s *SQLService) SetupDatastore(datastore, loginName string, rules Rules) error {
	if datastore == "" || loginName == "" {
		return errors.New("datastore and loginName are required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	datastoreID, err := s.getOrCreateDatastore(tx, datastore)
	if err != nil {
		return err
	}
	userID, err := s.getOrCreateUser(tx, loginName)
	if err != nil {
		return err
	}

	_, err = tx.Exec("INSERT INTO datastore_rules (datastore_id, key_unique, value_unique, key_value_unique) VALUES (?, ?, ?, ?) ON CONFLICT (datastore_id) DO UPDATE SET key_unique = excluded.key_unique, value_unique = excluded.value_unique, key_value_unique = excluded.key_value_unique", datastoreID, rules.KeyUnique, rules.ValueUnique, rules.KeyValueUnique)
	if err != nil {
		return err
	}

	// create indexes based on rules
	names := []string{
		"idx_records_datastore_key_" + sanitizeIdent(datastoreID),
		"idx_records_datastore_value_" + sanitizeIdent(datastoreID),
		"idx_records_datastore_key_value_" + sanitizeIdent(datastoreID),
	}
	tx.Exec("DROP INDEX IF EXISTS " + names[0])
	tx.Exec("DROP INDEX IF EXISTS " + names[1])
	tx.Exec("DROP INDEX IF EXISTS " + names[2])
	if rules.KeyUnique {
		if _, err := tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS " + names[0] + " ON records (datastore_id, key)"); err != nil {
			return fmt.Errorf("create key_unique index: %w", err)
		}
	}
	if rules.ValueUnique {
		if _, err := tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS " + names[1] + " ON records (datastore_id, value)"); err != nil {
			return fmt.Errorf("create value_unique index: %w", err)
		}
	}
	if rules.KeyValueUnique {
		if _, err := tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS " + names[2] + " ON records (datastore_id, key, value)"); err != nil {
			return fmt.Errorf("create key_value_unique index: %w", err)
		}
	}

	s.auditLog(tx, "setup", datastore, "", userID, map[string]any{"rules": rules})
	s.logJSON("setup", "datastore", datastore, "rules", rules)
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

func (s *SQLService) UpdateAccess(datastore string, read, write []string) error {
	return nil
}

func (s *SQLService) Authorize(datastore, key, user string, read, write bool) error {
	if datastore == "" || user == "" {
		return errors.New("datastore and user are required")
	}
	if !read && !write {
		return errors.New("at least one of read or write must be requested")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	datastoreID, found, err := s.getDatastoreID(tx, datastore)
	if err != nil || !found {
		return errors.New("datastore not found")
	}
	granteeID, err := s.getOrCreateUser(tx, user)
	if err != nil {
		return errors.New("user not found")
	}

	// Resolve the owner of the key. If key is "owner/key" format, look up the owner
	// by username; otherwise find the user who created the record with this key.
	var ownerID string
	if ownerName, actualKey, ok := parseSharedKey(key); ok {
		oid, ok, err := s.getUserID(tx, ownerName)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("owner not found")
		}
		ownerID = oid
		key = actualKey
	} else {
		var uid string
		err := tx.QueryRow("SELECT user_id FROM records WHERE datastore_id = ? AND key = ? LIMIT 1", datastoreID, key).Scan(&uid)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == sql.ErrNoRows {
			// No record yet; the authorizer becomes the owner
			uid, err = s.getOrCreateUser(tx, user)
			if err != nil {
				return errors.New("user not found")
			}
		}
		ownerID = uid
	}

	if read {
		_, err = tx.Exec("INSERT INTO record_access (datastore_id, key, owner_user_id, grantee_user_id, can_read, can_write) VALUES (?, ?, ?, ?, 1, 0) ON CONFLICT (datastore_id, key, grantee_user_id) DO UPDATE SET can_read = 1", datastoreID, key, ownerID, granteeID)
		if err != nil {
			return err
		}
	}
	if write {
		_, err = tx.Exec("INSERT INTO record_access (datastore_id, key, owner_user_id, grantee_user_id, can_read, can_write) VALUES (?, ?, ?, ?, 1, 1) ON CONFLICT (datastore_id, key, grantee_user_id) DO UPDATE SET can_read = 1, can_write = 1", datastoreID, key, ownerID, granteeID)
		if err != nil {
			return err
		}
	}
	s.auditLog(tx, "authorize", datastore, key, granteeID, map[string]any{"user": user, "owner": ownerID, "read": read, "write": write})
	return tx.Commit()
}

func (s *SQLService) Deauthorize(datastore, key, user string) error {
	if datastore == "" || key == "" || user == "" {
		return errors.New("datastore, key, and user are required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	datastoreID, found, err := s.getDatastoreID(tx, datastore)
	if err != nil || !found {
		return errors.New("datastore not found")
	}
	userID, ok, err := s.getUserID(tx, user)
	if err != nil || !ok {
		return errors.New("user not found")
	}
	res, err := tx.Exec("DELETE FROM record_access WHERE datastore_id = ? AND key = ? AND grantee_user_id = (SELECT id FROM users WHERE username = ?)", datastoreID, key, user)
	if err != nil {
		return err
	}
	_, _ = res.RowsAffected()
	s.auditLog(tx, "deauthorize", datastore, key, userID, map[string]any{"user": user})
	return tx.Commit()
}

func (s *SQLService) GetAccess(datastore, key, loginName string) ([]string, []string, error) {
	if datastore == "" || loginName == "" {
		return nil, nil, errors.New("datastore and loginName are required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	datastoreID, found, err := s.getDatastoreID(tx, datastore)
	if err != nil || !found {
		return nil, nil, errors.New("datastore not found")
	}
	_, ok, err := s.getUserID(tx, loginName)
	if err != nil || !ok {
		return nil, nil, errors.New("user not found")
	}
	rows, err := tx.Query("SELECT ug.username, ra.can_read, ra.can_write FROM record_access ra JOIN users ug ON ra.grantee_user_id = ug.id WHERE ra.datastore_id = ? AND ra.key = ?", datastoreID, key)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var read, write []string
	for rows.Next() {
		var username string
		var canRead, canWrite bool
		if err := rows.Scan(&username, &canRead, &canWrite); err != nil {
			return nil, nil, err
		}
		if canRead {
			read = append(read, username)
		}
		if canWrite {
			write = append(write, username)
		}
	}
	return read, write, tx.Commit()
}

func (s *SQLService) ShareKey(datastore, owner, key, grantee string, read, write bool) error {
	if datastore == "" || owner == "" || key == "" || grantee == "" {
		return errors.New("datastore, owner, key, and grantee are required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	datastoreID, found, err := s.getDatastoreID(tx, datastore)
	if err != nil || !found {
		return errors.New("datastore not found")
	}
	ownerID, ok, err := s.getUserID(tx, owner)
	if err != nil || !ok {
		return errors.New("owner not found")
	}
	granteeID, err := s.getOrCreateUser(tx, grantee)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO record_access (datastore_id, key, owner_user_id, grantee_user_id, can_read, can_write) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (datastore_id, key, grantee_user_id) DO UPDATE SET can_read = excluded.can_read, can_write = excluded.can_write", datastoreID, key, ownerID, granteeID, read, write)
	if err != nil {
		return err
	}
	s.auditLog(tx, "share", datastore, key, ownerID, map[string]any{"grantee": grantee, "can_read": read, "can_write": write})
	return tx.Commit()
}

func (s *SQLService) GetRules(datastore, loginName string) (Rules, error) {
	if datastore == "" || loginName == "" {
		return Rules{}, errors.New("datastore and loginName are required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Rules{}, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	datastoreID, found, err := s.getDatastoreID(tx, datastore)
	if err != nil {
		return Rules{}, err
	}
	if !found {
		tx.Commit()
		return Rules{}, nil
	}
	_, _, err = s.getUserID(tx, loginName)
	if err != nil {
		tx.Commit()
		return Rules{}, err
	}
	var rules Rules
	row := tx.QueryRow("SELECT key_unique, value_unique, key_value_unique FROM datastore_rules WHERE datastore_id = ?", datastoreID)
	if err := row.Scan(&rules.KeyUnique, &rules.ValueUnique, &rules.KeyValueUnique); err != nil && !errors.Is(err, sql.ErrNoRows) {
		tx.Commit()
		return Rules{}, err
	}
	tx.Commit()
	return rules, nil
}

func (s *SQLService) GetKeys(datastore, loginName string) ([]string, error) {
	if datastore == "" || loginName == "" {
		return nil, errors.New("datastore and loginName are required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	datastoreID, found, err := s.getDatastoreID(tx, datastore)
	if err != nil {
		return nil, err
	}
	if !found {
		tx.Commit()
		return []string{}, nil
	}
	_, _, err = s.getUserID(tx, loginName)
	if err != nil {
		tx.Commit()
		return nil, err
	}
	rows, err := tx.Query(`
		SELECT r.key AS display_key
		FROM records r
		WHERE r.datastore_id = ? AND r.user_id = (SELECT id FROM users WHERE username = ?)
		UNION
		SELECT u.username || '/' || r.key AS display_key
		FROM records r
		JOIN record_access ra ON ra.datastore_id = r.datastore_id AND ra.key = r.key
			AND ra.grantee_user_id = (SELECT id FROM users WHERE username = ?) AND ra.can_read = 1
		JOIN users u ON u.id = ra.owner_user_id
		WHERE r.datastore_id = ? AND r.user_id <> (SELECT id FROM users WHERE username = ?)
		UNION
		SELECT r.key AS display_key
		FROM records r
		JOIN record_access ra ON ra.datastore_id = r.datastore_id AND ra.key = r.key
			AND ra.owner_user_id = (SELECT id FROM users WHERE username = ?)
		WHERE r.datastore_id = ? AND r.user_id <> (SELECT id FROM users WHERE username = ?)
		UNION
		SELECT u.username || '/' || ra.key AS display_key
		FROM record_access ra
		JOIN users u ON u.id = ra.owner_user_id
		WHERE ra.datastore_id = ? AND ra.grantee_user_id = (SELECT id FROM users WHERE username = ?) AND ra.can_read = 1
		AND NOT EXISTS (
			SELECT 1 FROM records r2 WHERE r2.datastore_id = ra.datastore_id AND r2.key = ra.key AND r2.user_id = ra.owner_user_id
		)
		UNION
		SELECT ra.key AS display_key
		FROM record_access ra
		WHERE ra.datastore_id = ? AND ra.owner_user_id = (SELECT id FROM users WHERE username = ?)
		AND NOT EXISTS (
			SELECT 1 FROM records r3 WHERE r3.datastore_id = ra.datastore_id AND r3.key = ra.key AND r3.user_id = ra.owner_user_id
		)
	`, datastoreID, loginName, loginName, datastoreID, loginName, loginName, datastoreID, loginName, datastoreID, loginName, datastoreID, loginName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	tx.Commit()
	return keys, nil
}

func (s *SQLService) Subscribe() chan Event {
	s.subMu.Lock()
	ch := make(chan Event, 16)
	s.subscribers[ch] = struct{}{}
	s.subMu.Unlock()
	return ch
}

func (s *SQLService) unsubscribe(ch chan Event) {
	s.subMu.Lock()
	delete(s.subscribers, ch)
	close(ch)
	s.subMu.Unlock()
}

func (s *SQLService) Unsubscribe(ch chan Event) { s.unsubscribe(ch) }

func (s *SQLService) publish(e Event) {
	s.subMu.RLock()
	defer s.subMu.RUnlock()
	for ch := range s.subscribers {
		select {
		case ch <- e:
		default:
		}
	}
}

func (s *SQLService) scanRecord(rows *sql.Rows) (Record, error) {
	var r Record
	var addedAt string
	var owner sql.NullString
	if err := rows.Scan(&r.ID, &r.Key, &r.Value, &addedAt, &owner); err != nil {
		return Record{}, err
	}
	t, err := time.Parse(time.RFC3339Nano, addedAt)
	if err != nil {
		t, err = time.Parse(time.RFC3339, addedAt)
		if err != nil {
			t, err = time.Parse("2006-01-02 15:04:05.999999999 -0700 UTC", addedAt)
			if err != nil {
				return Record{}, err
			}
		}
	}
	r.AddedAt = t
	if owner.Valid {
		r.Owner = owner.String
	}
	return r, nil
}

func (s *SQLService) DeleteKey(datastore, loginName, key string) (int, error) {
	if datastore == "" || loginName == "" || key == "" {
		return 0, errors.New("datastore, loginName, and key are required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	datastoreID, found, err := s.getDatastoreID(tx, datastore)
	if err != nil {
		return 0, err
	}
	if !found {
		tx.Commit()
		return 0, nil
	}
	userID, _, err := s.getUserID(tx, loginName)
	if err != nil {
		return 0, errors.New("write access denied")
	}
	var deletedCount int
	err = tx.QueryRow("SELECT COUNT(*) FROM records WHERE datastore_id = ? AND key = ?", datastoreID, key).Scan(&deletedCount)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec("DELETE FROM records WHERE datastore_id = ? AND key = ?", datastoreID, key); err != nil {
		return 0, err
	}
	s.auditLog(tx, "delete", datastore, key, userID, map[string]any{"deleted": deletedCount})
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit transaction: %w", err)
	}
	s.logJSON("delete", "datastore", datastore, "key", key, "deleted", deletedCount)
	s.publish(Event{Action: "delete", Datastore: datastore, Key: key, Owner: loginName})
	return deletedCount, nil
}

func (s *SQLService) DeleteID(datastore, loginName, id string) (int, error) {
	if datastore == "" || loginName == "" || id == "" {
		return 0, errors.New("datastore, loginName, and id are required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	datastoreID, found, err := s.getDatastoreID(tx, datastore)
	if err != nil {
		return 0, err
	}
	if !found {
		tx.Commit()
		return 0, nil
	}
	userID, _, err := s.getUserID(tx, loginName)
	if err != nil {
		return 0, errors.New("write access denied")
	}
	var deletedKey string
	var deletedCount int
	err = tx.QueryRow("SELECT key, COUNT(*) FROM records WHERE datastore_id = ? AND id = ? GROUP BY key", datastoreID, id).Scan(&deletedKey, &deletedCount)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if _, err := tx.Exec("DELETE FROM records WHERE datastore_id = ? AND id = ?", datastoreID, id); err != nil {
		return 0, err
	}
	s.auditLog(tx, "delete", datastore, deletedKey, userID, map[string]any{"id": id, "deleted": deletedCount})
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit transaction: %w", err)
	}
	s.logJSON("delete", "datastore", datastore, "id", id, "deleted", deletedCount)
	s.publish(Event{Action: "delete", Datastore: datastore, Key: deletedKey, ID: id, Owner: loginName})
	return deletedCount, nil
}

func (s *SQLService) UpdateKey(datastore, loginName, key, value string) (int, error) {
	if datastore == "" || loginName == "" || key == "" || value == "" {
		return 0, errors.New("datastore, loginName, key, and value are required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	datastoreID, found, err := s.getDatastoreID(tx, datastore)
	if err != nil {
		return 0, err
	}
	if !found {
		tx.Commit()
		return 0, nil
	}
	userID, _, err := s.getUserID(tx, loginName)
	if err != nil {
		return 0, errors.New("write access denied")
	}
	var rules Rules
	row := tx.QueryRow("SELECT key_unique, value_unique, key_value_unique FROM datastore_rules WHERE datastore_id = ?", datastoreID)
	if err := row.Scan(&rules.KeyUnique, &rules.ValueUnique, &rules.KeyValueUnique); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	rows, err := tx.Query("SELECT id FROM records WHERE datastore_id = ? AND key = ?", datastoreID, key)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		_ = id
	}
	now := time.Now().UTC()
	if _, err := tx.Exec("UPDATE records SET value = ?, added_at = ? WHERE datastore_id = ? AND key = ?", value, now, datastoreID, key); err != nil {
		return 0, err
	}
	s.auditLog(tx, "update", datastore, key, userID, map[string]any{"value": value, "updated": len(ids)})
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit transaction: %w", err)
	}
	s.logJSON("update", "datastore", datastore, "key", key, "value", value, "updated", len(ids))
	s.publish(Event{Action: "update", Datastore: datastore, Key: key, Value: value, Owner: loginName})
	return len(ids), nil
}

func (s *SQLService) RenameKey(datastore, loginName, oldKey, newKey string) (int, error) {
	if datastore == "" || loginName == "" || oldKey == "" || newKey == "" {
		return 0, errors.New("datastore, loginName, oldKey, and newKey are required")
	}
	if oldKey == newKey {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	datastoreID, found, err := s.getDatastoreID(tx, datastore)
	if err != nil {
		return 0, err
	}
	if !found {
		tx.Commit()
		return 0, nil
	}
	userID, _, err := s.getUserID(tx, loginName)
	if err != nil {
		return 0, errors.New("write access denied")
	}
	var rules Rules
	row := tx.QueryRow("SELECT key_unique, value_unique, key_value_unique FROM datastore_rules WHERE datastore_id = ?", datastoreID)
	if err := row.Scan(&rules.KeyUnique, &rules.ValueUnique, &rules.KeyValueUnique); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if rules.KeyUnique {
		var n int
		if err := tx.QueryRow("SELECT COUNT(*) FROM records WHERE datastore_id = ? AND key = ? AND user_id = ?", datastoreID, newKey, userID).Scan(&n); err != nil {
			return 0, err
		}
		if n > 0 {
			return 0, errors.New("new key already exists")
		}
	}
	now := time.Now().UTC()
	res, err := tx.Exec("UPDATE records SET key = ?, added_at = ? WHERE datastore_id = ? AND key = ? AND user_id = ?", newKey, now, datastoreID, oldKey, userID)
	if err != nil {
		return 0, err
	}
	updated, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if updated == 0 {
		tx.Commit()
		return 0, nil
	}
	// Update record-level access shares for the renamed key
	_, err = tx.Exec("UPDATE record_access SET key = ? WHERE datastore_id = ? AND key = ?", newKey, datastoreID, oldKey)
	if err != nil {
		return 0, err
	}
	s.auditLog(tx, "rename", datastore, newKey, userID, map[string]any{"old_key": oldKey, "updated": updated})
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit transaction: %w", err)
	}
	s.logJSON("rename", "datastore", datastore, "old_key", oldKey, "new_key", newKey, "updated", updated)
	s.publish(Event{Action: "rename", Datastore: datastore, Key: newKey, Owner: loginName})
	return int(updated), nil
}

func (s *SQLService) GetKey(datastore, loginName, key string) ([]Record, error) {
	if datastore == "" || loginName == "" || key == "" {
		return nil, errors.New("datastore, loginName, and key are required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	datastoreID, found, err := s.getDatastoreID(tx, datastore)
	if err != nil {
		return nil, err
	}
	if !found {
		tx.Commit()
		return nil, nil
	}
	_, err = s.getOrCreateUser(tx, loginName)
	if err != nil {
		tx.Commit()
		return nil, err
	}
	rows, err := tx.Query("SELECT id, key, value, added_at, user_id FROM records WHERE datastore_id = ? AND key = ? AND (user_id = (SELECT id FROM users WHERE username = ?) OR EXISTS (SELECT 1 FROM record_access ra WHERE ra.datastore_id = records.datastore_id AND ra.key = records.key AND ra.grantee_user_id = (SELECT id FROM users WHERE username = ?) AND ra.can_read = 1)) ORDER BY rowid", datastoreID, key, loginName, loginName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var matches []Record
	for rows.Next() {
		r, err := s.scanRecord(rows)
		if err != nil {
			return nil, err
		}
		matches = append(matches, r)
	}
	tx.Commit()
	s.logJSON("get", "datastore", datastore, "key", key, "matches", len(matches))
	return matches, nil
}

func (s *SQLService) GetDatastore(datastore, loginName string) ([]Record, error) {
	if datastore == "" || loginName == "" {
		return nil, errors.New("datastore and loginName are required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	datastoreID, found, err := s.getDatastoreID(tx, datastore)
	if err != nil {
		return nil, err
	}
	if !found {
		tx.Commit()
		return []Record{}, nil
	}
	_, err = s.getOrCreateUser(tx, loginName)
	if err != nil {
		tx.Commit()
		return nil, err
	}
	rows, err := tx.Query("SELECT r.id, r.key, r.value, r.added_at, u.username FROM records r LEFT JOIN users u ON r.user_id = u.id WHERE r.datastore_id = ? AND (r.user_id = (SELECT id FROM users WHERE username = ?) OR EXISTS (SELECT 1 FROM record_access ra WHERE ra.datastore_id = r.datastore_id AND ra.key = r.key AND ra.grantee_user_id = (SELECT id FROM users WHERE username = ?) AND ra.can_read = 1)) ORDER BY r.rowid", datastoreID, loginName, loginName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []Record
	for rows.Next() {
		r, err := s.scanRecord(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	tx.Commit()
	s.logJSON("get_datastore", "datastore", datastore, "records", len(records))
	return records, nil
}

func (s *SQLService) DumpDB() string {
	var b strings.Builder
	b.WriteString("=== RECORDS ===\n")
	rows, err := s.db.Query("SELECT d.name, r.key, r.value, u.username, r.added_at FROM records r JOIN datastores d ON r.datastore_id = d.id LEFT JOIN users u ON r.user_id = u.id ORDER BY d.name, r.rowid")
	if err != nil {
		b.WriteString("error: " + err.Error() + "\n")
	} else {
		defer rows.Close()
		for rows.Next() {
			var name, key, value, owner, added string
			if err := rows.Scan(&name, &key, &value, &owner, &added); err != nil {
				b.WriteString("scan error: " + err.Error() + "\n")
				continue
			}
			if owner == "" {
				owner = "-"
			}
			b.WriteString(fmt.Sprintf("%-15s %-15s %-40s %-15s %s\n", name, key, value, owner, added))
		}
	}
	b.WriteString("\n=== ACCESS (record-level shares) ===\n")
	rows3, err := s.db.Query("SELECT d.name, ra.key, uo.username, ug.username, ra.can_read, ra.can_write FROM record_access ra JOIN datastores d ON ra.datastore_id = d.id JOIN users uo ON ra.owner_user_id = uo.id JOIN users ug ON ra.grantee_user_id = ug.id ORDER BY d.name, ra.key, ug.username")
	if err != nil {
		b.WriteString("error: " + err.Error() + "\n")
	} else {
		defer rows3.Close()
		for rows3.Next() {
			var name, key, owner, grantee string
			var cr, cw bool
			if err := rows3.Scan(&name, &key, &owner, &grantee, &cr, &cw); err != nil {
				b.WriteString("scan error: " + err.Error() + "\n")
				continue
			}
			b.WriteString(fmt.Sprintf("%-15s %-15s owner=%-12s grantee=%-12s read=%v write=%v\n", name, key, owner, grantee, cr, cw))
		}
	}
	return b.String()
}
