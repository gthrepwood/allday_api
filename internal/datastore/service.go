package datastore

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var (
	ErrDatastoreNotFound     = errors.New("datastore not found")
	ErrKeyAlreadyExists      = errors.New("key already exists in datastore")
	ErrValueAlreadyExists    = errors.New("value already exists in datastore")
	ErrKeyValueAlreadyExists = errors.New("key and value combination already exists in datastore")
)

type Rules struct {
	KeyUnique      bool `json:"key_unique"`
	ValueUnique    bool `json:"value_unique"`
	KeyValueUnique bool `json:"key_value_unique"`
}

type Record struct {
	ID      string    `json:"id"`
	Key     string    `json:"key"`
	Value   string    `json:"value"`
	AddedAt time.Time `json:"added_at"`
	Owner   string    `json:"owner"`
}

type datastoreFile struct {
	Name        string    `json:"datastore"`
	Rules       Rules     `json:"rules"`
	Records     []Record  `json:"records"`
	Read        []string  `json:"read"`
	Write       []string  `json:"write"`
	LoadedAt    time.Time `json:"-"`
	FileModTime time.Time `json:"-"`

	keyCount map[string]int
}

func (ds *datastoreFile) rebuildIndexes() {
	ds.keyCount = make(map[string]int, len(ds.Records))
	for _, r := range ds.Records {
		ds.keyCount[r.Key]++
	}
}

type Event struct {
	Action    string    `json:"action"` // "add" or "delete"
	Datastore string    `json:"datastore"`
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	ID        string    `json:"id"`
	Owner     string    `json:"owner,omitempty"`
	AddedAt   time.Time `json:"added_at"`
}

type Service struct {
	mu          sync.RWMutex
	dir         string
	logRequests bool
	logResponse bool
	subscribers map[chan Event]struct{}

	cache      map[string]*datastoreFile
	cacheMu    sync.RWMutex
	pending    map[string]struct{}
	flushMu    sync.Mutex
	cacheTTL   time.Duration
	writeDelay time.Duration
}

func NewService(dir string) (*Service, error) {
	if dir == "" {
		return nil, errors.New("datastore directory must not be empty")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create datastore directory: %w", err)
	}
	s := &Service{
		dir:         dir,
		subscribers: make(map[chan Event]struct{}),
		cache:       make(map[string]*datastoreFile),
		pending:     make(map[string]struct{}),
		cacheTTL:    time.Minute,
		writeDelay:  2 * time.Second,
	}
	go s.flushLoop()
	return s, nil
}

func (s *Service) SetLogRequests(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logRequests = enabled
}

func (s *Service) IsLogRequests() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.logRequests
}

func (s *Service) SetLogResponse(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logResponse = enabled
}

func (s *Service) IsLogResponse() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.logResponse
}

func (s *Service) InvalidateCache() {
	s.cacheMu.Lock()
	s.cache = make(map[string]*datastoreFile)
	s.cacheMu.Unlock()
}

func (s *Service) ShareKey(datastore, owner, key, grantee string, read, write bool) error {
	return nil
}

func (s *Service) DumpDB() string {
	return ""
}

func containsStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func removeStr(list []string, v string) []string {
	result := make([]string, 0, len(list))
	for _, x := range list {
		if x != v {
			result = append(result, x)
		}
	}
	return result
}

// ensureAccessLocked adds loginName to both Read and Write lists if not present (first access).
// Caller must hold s.mu.
func (s *Service) ensureAccessLocked(ds *datastoreFile, loginName string) {
	if !containsStr(ds.Read, loginName) {
		ds.Read = append(ds.Read, loginName)
	}
	if !containsStr(ds.Write, loginName) {
		ds.Write = append(ds.Write, loginName)
	}
}

// checkReadAccessLocked returns true if loginName has read access to ds.
// Caller must hold s.mu (at least RLock).
func (s *Service) checkReadAccessLocked(ds *datastoreFile, loginName string) bool {
	return containsStr(ds.Read, loginName)
}

// checkWriteAccessLocked returns true if loginName has write access to ds.
// Caller must hold s.mu (at least RLock).
func (s *Service) checkWriteAccessLocked(ds *datastoreFile, loginName string) bool {
	return containsStr(ds.Write, loginName)
}

func (s *Service) loadCached(datastore string) (*datastoreFile, error) {
	s.cacheMu.RLock()
	ds, ok := s.cache[datastore]
	s.cacheMu.RUnlock()

	if ok && time.Since(ds.LoadedAt) < s.cacheTTL {
		info, err := os.Stat(s.path(datastore))
		if err == nil {
			// File exists on disk - check if externally modified
			if info.ModTime().Equal(ds.FileModTime) {
				ds.LoadedAt = time.Now()
				return ds, nil
			}
			// File was modified externally - fall through to reload
		} else if !errors.Is(err, os.ErrNotExist) {
			// Some other stat error - fall through to reload
		} else {
			// File not on disk yet (data only in cache, pending flush) - use cache
			ds.LoadedAt = time.Now()
			return ds, nil
		}
	}

	return s.loadFromDisk(datastore)
}

func (s *Service) loadFromDisk(datastore string) (*datastoreFile, error) {
	info, err := os.Stat(s.path(datastore))
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(s.path(datastore))
	if err != nil {
		return nil, err
	}
	var ds datastoreFile
	if err := json.Unmarshal(data, &ds); err != nil {
		return nil, fmt.Errorf("decode datastore %q: %w", datastore, err)
	}
	ds.LoadedAt = time.Now()
	ds.FileModTime = info.ModTime()
	ds.rebuildIndexes()

	s.cacheMu.Lock()
	s.cache[datastore] = &ds
	s.cacheMu.Unlock()

	return &ds, nil
}

func (s *Service) markPending(ds *datastoreFile) {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()
	s.pending[ds.Name] = struct{}{}
}

func (s *Service) flushAllLocked() {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()
	if len(s.pending) == 0 {
		return
	}
	for name := range s.pending {
		s.cacheMu.RLock()
		ds := s.cache[name]
		s.cacheMu.RUnlock()
		if ds == nil {
			continue
		}
		if err := s.saveLocked(ds); err != nil {
			log.Printf("datastore flush: %s: %v", name, err)
		}
		if info, err := os.Stat(s.path(name)); err == nil {
			ds.FileModTime = info.ModTime()
			ds.LoadedAt = time.Now()
		}
	}
	s.pending = make(map[string]struct{})
}

func (s *Service) flushLoop() {
	ticker := time.NewTicker(s.writeDelay)
	defer ticker.Stop()
	for range ticker.C {
		s.flushAllLocked()
	}
}

func (s *Service) Flush() error {
	s.flushAllLocked()
	return nil
}

func (s *Service) path(datastore string) string {
	return filepath.Join(s.dir, datastore+".json")
}

func (s *Service) AddKey(datastore, loginName, key, value, id string) (int, error) {
	s.mu.Lock()
	if datastore == "" || loginName == "" || key == "" || value == "" {
		s.mu.Unlock()
		return 0, errors.New("datastore, loginName, key, and value are required")
	}
	ds, err := s.loadCached(datastore)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	if ds == nil {
		ds = &datastoreFile{Name: datastore, LoadedAt: time.Now()}
		ds.rebuildIndexes()
		s.ensureAccessLocked(ds, loginName)
		s.cacheMu.Lock()
		s.cache[datastore] = ds
		s.cacheMu.Unlock()
	} else {
		if !s.checkWriteAccessLocked(ds, loginName) {
			s.mu.Unlock()
			return 0, errors.New("write access denied")
		}
	}
	var found int = -1
	if id != "" {
		for i, r := range ds.Records {
			if r.ID == id {
				found = i
				break
			}
		}
		if found >= 0 && ds.Records[found].Key != key {
			s.mu.Unlock()
			return 0, errors.New("id exists for a different key")
		}
	}
	if err := s.checkRulesLocked(ds, key, value, found); err != nil {
		s.mu.Unlock()
		return 0, err
	}
	if found < 0 {
		if id == "" {
			randomID := make([]byte, 16)
			if _, err := rand.Read(randomID); err != nil {
				s.mu.Unlock()
				return 0, fmt.Errorf("generate record id: %w", err)
			}
			id = base64.RawURLEncoding.EncodeToString(randomID)
		}
		ds.Records = append(ds.Records, Record{ID: id, Key: key, Value: value, AddedAt: time.Now().UTC()})
		ds.keyCount[key]++
	} else {
		ds.Records[found].Value = value
	}
	s.markPending(ds)
	count := ds.keyCount[key]
	recordAddedAt := ds.Records[len(ds.Records)-1].AddedAt
	if id != "" && found >= 0 {
		recordAddedAt = ds.Records[found].AddedAt
	}
	event := Event{
		Action:    "add",
		Datastore: datastore,
		Key:       key,
		Value:     value,
		ID:        id,
		AddedAt:   recordAddedAt,
	}
	s.mu.Unlock()
	s.publish(event)
	if s.logRequests {
		log.Printf("datastore add: datastore=%s key=%s value=%s id=%s", datastore, key, value, id)
	}
	return count, nil
}

func (s *Service) SetupDatastore(datastore, loginName string, rules Rules) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if datastore == "" || loginName == "" {
		return errors.New("datastore and loginName are required")
	}
	ds, err := s.loadCached(datastore)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			ds = &datastoreFile{Name: datastore, LoadedAt: time.Now()}
			ds.rebuildIndexes()
			s.ensureAccessLocked(ds, loginName)
			s.cacheMu.Lock()
			s.cache[datastore] = ds
			s.cacheMu.Unlock()
		} else {
			return err
		}
	} else {
		if !s.checkWriteAccessLocked(ds, loginName) {
			return errors.New("write access denied")
		}
	}
	ds.Rules = rules
	s.markPending(ds)
	if s.logRequests {
		log.Printf("datastore setup: datastore=%s rules=%+v", datastore, rules)
	}
	return nil
}

func (s *Service) UpdateAccess(datastore string, read, write []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if datastore == "" {
		return errors.New("datastore is required")
	}
	ds, err := s.loadCached(datastore)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			ds = &datastoreFile{Name: datastore, LoadedAt: time.Now()}
			ds.rebuildIndexes()
			s.cacheMu.Lock()
			s.cache[datastore] = ds
			s.cacheMu.Unlock()
		} else {
			return err
		}
	}
	ds.Read = read
	ds.Write = write
	s.markPending(ds)
	if s.logRequests {
		log.Printf("datastore update access: datastore=%s read=%v write=%v", datastore, read, write)
	}
	return nil
}

// Authorize grants a user read and/or write access to a datastore, preserving existing access.
func (s *Service) Authorize(datastore, key, user string, read, write bool) error {
	if datastore == "" || user == "" {
		return errors.New("datastore and user are required")
	}
	if !read && !write {
		return errors.New("at least one of read or write must be requested")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ds, err := s.loadCached(datastore)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			ds = &datastoreFile{Name: datastore, LoadedAt: time.Now()}
			ds.rebuildIndexes()
			s.cacheMu.Lock()
			s.cache[datastore] = ds
			s.cacheMu.Unlock()
		} else {
			return err
		}
	}
	if read && !containsStr(ds.Read, user) {
		ds.Read = append(ds.Read, user)
	}
	if write {
		// Write access implies read access.
		if !containsStr(ds.Read, user) {
			ds.Read = append(ds.Read, user)
		}
		if !containsStr(ds.Write, user) {
			ds.Write = append(ds.Write, user)
		}
	}
	s.markPending(ds)
	if s.logRequests {
		log.Printf("datastore authorize: datastore=%s key=%s user=%s read=%v write=%v", datastore, key, user, read, write)
	}
	return nil
}

// Deauthorize removes a user's read and write access to a datastore/key.
func (s *Service) Deauthorize(datastore, key, user string) error {
	if datastore == "" || user == "" {
		return errors.New("datastore and user are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ds, err := s.loadCached(datastore)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	ds.Read = removeStr(ds.Read, user)
	ds.Write = removeStr(ds.Write, user)
	s.markPending(ds)
	if s.logRequests {
		log.Printf("datastore deauthorize: datastore=%s key=%s user=%s", datastore, key, user)
	}
	return nil
}

// GetAccess returns the read and write access lists for a datastore.
func (s *Service) GetAccess(datastore, key, loginName string) ([]string, []string, error) {
	if datastore == "" || loginName == "" {
		return nil, nil, errors.New("datastore and loginName are required")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	ds, err := s.loadCached(datastore)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	if len(ds.Read) > 0 && !s.checkReadAccessLocked(ds, loginName) {
		return nil, nil, errors.New("read access denied")
	}
	read := make([]string, len(ds.Read))
	copy(read, ds.Read)
	write := make([]string, len(ds.Write))
	copy(write, ds.Write)
	return read, write, nil
}

func (s *Service) GetRules(datastore, loginName string) (Rules, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if datastore == "" || loginName == "" {
		return Rules{}, errors.New("datastore and loginName are required")
	}
	ds, err := s.loadCached(datastore)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Rules{}, nil
		}
		return Rules{}, err
	}
	if len(ds.Read) > 0 && !s.checkReadAccessLocked(ds, loginName) {
		return Rules{}, errors.New("read access denied")
	}
	return ds.Rules, nil
}

func (s *Service) GetKeys(datastore, loginName string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if datastore == "" || loginName == "" {
		return nil, errors.New("datastore and loginName are required")
	}
	ds, err := s.loadCached(datastore)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []string{}, nil
		}
		return nil, err
	}
	if len(ds.Read) > 0 && !s.checkReadAccessLocked(ds, loginName) {
		return nil, errors.New("read access denied")
	}
	keys := make([]string, 0, len(ds.keyCount))
	for k := range ds.keyCount {
		keys = append(keys, k)
	}
	if s.logRequests {
		log.Printf("datastore getkeys: datastore=%s keys=%d", datastore, len(keys))
	}
	return keys, nil
}

func (s *Service) Subscribe() chan Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan Event, 16)
	s.subscribers[ch] = struct{}{}
	return ch
}

func (s *Service) unsubscribe(ch chan Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.subscribers, ch)
	close(ch)
}

func (s *Service) Unsubscribe(ch chan Event) {
	s.unsubscribe(ch)
}

func (s *Service) publish(e Event) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for ch := range s.subscribers {
		select {
		case ch <- e:
		default:
			// subscriber buffer full, skip this event
		}
	}
}

func (s *Service) checkRulesLocked(ds *datastoreFile, key, value string, skipIdx int) error {
	r := ds.Rules
	if r.KeyUnique {
		for i, rec := range ds.Records {
			if i == skipIdx {
				continue
			}
			if rec.Key == key {
				return ErrKeyAlreadyExists
			}
		}
	}
	if r.ValueUnique {
		for i, rec := range ds.Records {
			if i == skipIdx {
				continue
			}
			if rec.Value == value {
				return ErrValueAlreadyExists
			}
		}
	}
	if r.KeyValueUnique {
		for i, rec := range ds.Records {
			if i == skipIdx {
				continue
			}
			if rec.Key == key && rec.Value == value {
				return ErrKeyValueAlreadyExists
			}
		}
	}
	return nil
}

func (s *Service) DeleteKey(datastore, loginName, key string) (int, error) {
	s.mu.Lock()
	if datastore == "" || loginName == "" || key == "" {
		s.mu.Unlock()
		return 0, errors.New("datastore, loginName, and key are required")
	}
	ds, err := s.loadCached(datastore)
	if err != nil {
		s.mu.Unlock()
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	if !s.checkWriteAccessLocked(ds, loginName) {
		s.mu.Unlock()
		return 0, errors.New("write access denied")
	}
	kept := ds.Records[:0]
	deleted := 0
	for _, r := range ds.Records {
		if r.Key == key {
			deleted++
			continue
		}
		kept = append(kept, r)
	}
	ds.Records = kept
	if deleted > 0 {
		ds.keyCount[key] -= deleted
		if ds.keyCount[key] <= 0 {
			delete(ds.keyCount, key)
		}
	}
	s.markPending(ds)
	event := Event{
		Action:    "delete",
		Datastore: datastore,
		Key:       key,
	}
	s.mu.Unlock()
	s.publish(event)
	if s.logRequests {
		log.Printf("datastore delete: datastore=%s key=%s deleted=%d", datastore, key, deleted)
	}
	return deleted, nil
}

func (s *Service) DeleteID(datastore, loginName, id string) (int, error) {
	s.mu.Lock()
	if datastore == "" || loginName == "" || id == "" {
		s.mu.Unlock()
		return 0, errors.New("datastore, loginName, and id are required")
	}
	ds, err := s.loadCached(datastore)
	if err != nil {
		s.mu.Unlock()
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	if !s.checkWriteAccessLocked(ds, loginName) {
		s.mu.Unlock()
		return 0, errors.New("write access denied")
	}
	kept := ds.Records[:0]
	deleted := 0
	var deletedKey string
	for _, r := range ds.Records {
		if r.ID == id {
			deleted++
			deletedKey = r.Key
			continue
		}
		kept = append(kept, r)
	}
	ds.Records = kept
	if deleted > 0 {
		ds.keyCount[deletedKey]--
		if ds.keyCount[deletedKey] <= 0 {
			delete(ds.keyCount, deletedKey)
		}
	}
	s.markPending(ds)
	event := Event{
		Action:    "delete",
		Datastore: datastore,
		Key:       deletedKey,
		ID:        id,
	}
	s.mu.Unlock()
	s.publish(event)
	if s.logRequests {
		log.Printf("datastore delete: datastore=%s id=%s deleted=%d", datastore, id, deleted)
	}
	return deleted, nil
}

func (s *Service) RenameKey(datastore, loginName, oldKey, newKey string) (int, error) {
	s.mu.Lock()
	if datastore == "" || loginName == "" || oldKey == "" || newKey == "" {
		s.mu.Unlock()
		return 0, errors.New("datastore, loginName, oldKey, and newKey are required")
	}
	if oldKey == newKey {
		s.mu.Unlock()
		return 0, nil
	}
	ds, err := s.loadCached(datastore)
	if err != nil {
		s.mu.Unlock()
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	if !s.checkWriteAccessLocked(ds, loginName) {
		s.mu.Unlock()
		return 0, errors.New("write access denied")
	}
	// Check if new key already exists for this user
	for _, r := range ds.Records {
		if r.Key == newKey && r.Owner == loginName {
			s.mu.Unlock()
			return 0, errors.New("new key already exists")
		}
	}
	updated := 0
	for i := range ds.Records {
		if ds.Records[i].Key == oldKey && ds.Records[i].Owner == loginName {
			ds.Records[i].Key = newKey
			ds.Records[i].AddedAt = time.Now().UTC()
			updated++
		}
	}
	if updated == 0 {
		s.mu.Unlock()
		return 0, nil
	}
	// Rebuild keyCount since we only renamed some records
	ds.rebuildIndexes()
	s.markPending(ds)
	event := Event{
		Action:    "rename",
		Datastore: datastore,
		Key:       newKey,
		Owner:     loginName,
	}
	s.mu.Unlock()
	s.publish(event)
	if s.logRequests {
		log.Printf("datastore rename: datastore=%s oldKey=%s newKey=%s updated=%d", datastore, oldKey, newKey, updated)
	}
	return updated, nil
}

func (s *Service) UpdateKey(datastore, loginName, key, value string) (int, error) {
	s.mu.Lock()
	if datastore == "" || loginName == "" || key == "" || value == "" {
		s.mu.Unlock()
		return 0, errors.New("datastore, loginName, key, and value are required")
	}
	ds, err := s.loadCached(datastore)
	if err != nil {
		s.mu.Unlock()
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	if !s.checkWriteAccessLocked(ds, loginName) {
		s.mu.Unlock()
		return 0, errors.New("write access denied")
	}
	updated := 0
	for i, r := range ds.Records {
		if r.Key == key {
			ds.Records[i].Value = value
			ds.Records[i].AddedAt = time.Now().UTC()
			updated++
		}
	}
	if updated == 0 {
		s.mu.Unlock()
		return 0, nil
	}
	s.markPending(ds)
	event := Event{
		Action:    "update",
		Datastore: datastore,
		Key:       key,
		Value:     value,
	}
	s.mu.Unlock()
	s.publish(event)
	if s.logRequests {
		log.Printf("datastore update: datastore=%s key=%s value=%s updated=%d", datastore, key, value, updated)
	}
	return updated, nil
}

func (s *Service) GetKey(datastore, loginName, key string) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if datastore == "" || loginName == "" || key == "" {
		return nil, errors.New("datastore, loginName, and key are required")
	}
	ds, err := s.loadWithIDsLocked(datastore)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if !s.checkReadAccessLocked(ds, loginName) {
		// First access to a datastore with no access control configured:
		// add the user to both read and write lists.
		if len(ds.Read) == 0 && len(ds.Write) == 0 {
			s.ensureAccessLocked(ds, loginName)
			s.markPending(ds)
		} else {
			return nil, errors.New("read access denied")
		}
	}
	var matches []Record
	for _, r := range ds.Records {
		if r.Key == key {
			matches = append(matches, r)
		}
	}
	if s.logRequests {
		log.Printf("datastore get: datastore=%s key=%s matches=%d", datastore, key, len(matches))
	}
	return matches, nil
}

func (s *Service) GetDatastore(datastore, loginName string) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if datastore == "" || loginName == "" {
		return nil, errors.New("datastore and loginName are required")
	}
	ds, err := s.loadWithIDsLocked(datastore)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if !s.checkReadAccessLocked(ds, loginName) {
		// First access to a datastore with no access control configured:
		// add the user to both read and write lists.
		if len(ds.Read) == 0 && len(ds.Write) == 0 {
			s.ensureAccessLocked(ds, loginName)
			s.markPending(ds)
		} else {
			return nil, errors.New("read access denied")
		}
	}
	if s.logRequests {
		log.Printf("datastore getdatastore: datastore=%s records=%d", datastore, len(ds.Records))
	}
	return ds.Records, nil
}

func (s *Service) loadWithIDsLocked(datastore string) (*datastoreFile, error) {
	ds, err := s.loadCached(datastore)
	if err != nil {
		return nil, err
	}
	dirty := false
	for i := range ds.Records {
		if ds.Records[i].ID == "" {
			randomID := make([]byte, 16)
			if _, err := rand.Read(randomID); err != nil {
				return nil, fmt.Errorf("generate record id: %w", err)
			}
			ds.Records[i].ID = base64.RawURLEncoding.EncodeToString(randomID)
			dirty = true
		}
	}
	if dirty {
		s.markPending(ds)
	}
	return ds, nil
}

func (s *Service) loadLocked(datastore string) (*datastoreFile, error) {
	info, err := os.Stat(s.path(datastore))
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(s.path(datastore))
	if err != nil {
		return nil, err
	}
	var ds datastoreFile
	if err := json.Unmarshal(data, &ds); err != nil {
		return nil, fmt.Errorf("decode datastore %q: %w", datastore, err)
	}
	ds.LoadedAt = time.Now()
	ds.FileModTime = info.ModTime()
	ds.rebuildIndexes()

	s.cacheMu.Lock()
	s.cache[datastore] = &ds
	s.cacheMu.Unlock()

	return &ds, nil
}

func (s *Service) saveLocked(ds *datastoreFile) error {
	data, err := json.MarshalIndent(ds, "", "  ")
	if err != nil {
		return fmt.Errorf("encode datastore %q: %w", ds.Name, err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(s.dir, ".datastore-*")
	if err != nil {
		return fmt.Errorf("create temporary datastore file: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	if err := tmp.Chmod(0600); err != nil {
		return fmt.Errorf("set datastore file permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("write datastore: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("flush datastore: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close datastore: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path(ds.Name)); err != nil {
		return fmt.Errorf("replace datastore: %w", err)
	}
	return nil
}
