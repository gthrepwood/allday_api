package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	defaults "api_collection/data/default"
	"api_collection/internal/auth"
	"api_collection/internal/datastore"

	"github.com/gorilla/websocket"
	"github.com/skip2/go-qrcode"
)

type Authenticator interface {
	Login(loginName, password string) (string, error)
	LoginWithGoogle(ctx context.Context, idToken, googleClientID string) (string, error)
	WhoAmI(token string) (string, error)
	AddUser(loginName, password string) error
	ListUsers() []string
}

type Datastore interface {
	AddKey(datastore, loginName, key, value, id string) (int, error)
	UpdateKey(datastore, loginName, key, value string) (int, error)
	DeleteKey(datastore, loginName, key string) (int, error)
	DeleteID(datastore, loginName, id string) (int, error)
	GetKey(datastore, loginName, key string) ([]datastore.Record, error)
	GetDatastore(datastore, loginName string) ([]datastore.Record, error)
	SetupDatastore(datastore, loginName string, rules datastore.Rules) error
	GetRules(datastore, loginName string) (datastore.Rules, error)
	GetKeys(datastore, loginName string) ([]string, error)
	UpdateAccess(datastore string, read, write []string) error
	Authorize(datastore, key, user string, read, write bool) error
	Subscribe() chan datastore.Event
	Unsubscribe(ch chan datastore.Event)
	SetLogRequests(enabled bool)
	IsLogRequests() bool
	SetLogResponse(enabled bool)
	IsLogResponse() bool
	InvalidateCache()
	DumpDB() string
	ShareKey(datastore, owner, key, grantee string, read, write bool) error
	Deauthorize(datastore, key, user string) error
	GetAccess(datastore, key, loginName string) ([]string, []string, error)
	RenameKey(datastore, loginName, oldKey, newKey string) (int, error)
}

func NewHandler(authenticator Authenticator, adminToken string, store Datastore, settingsFile string, webURL string, googleClientID string, version string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/mysetup", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		host := r.Host
		if host == "" {
			host = r.URL.Host
		}
		wsURL := "ws://" + host
		payload := map[string]any{
			"wsUrl":         wsURL,
			"loginName":     "",
			"password":      "",
			"list":          "list",
			"showCompleted": false,
			"sortOrder":     "ADDED_AT",
			"theme":         "SYSTEM",
			"colorTheme":    "PURPLE",
			"locale":        "DEVICE_DEFAULT",
		}
		b, err := json.Marshal(payload)
		if err != nil {
			http.Error(w, "could not encode settings", http.StatusInternalServerError)
			return
		}
		png, err := qrcode.Encode(string(b), qrcode.Medium, 256)
		if err != nil {
			http.Error(w, "could not generate qr", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	})
	mux.HandleFunc("/time", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintln(w, time.Now().UTC().Format(time.RFC3339))
	})
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, `User-agent: *
Disallow: /db
Disallow: /addkey
Disallow: /delete
Disallow: /update
Disallow: /get
Disallow: /getdatastore
Disallow: /getdatastorews
Disallow: /setupdatastore
Disallow: /keysindatastore
Disallow: /settings
Disallow: /refresh
Disallow: /datastore/access
Disallow: /whoami
Disallow: /users
Disallow: /authorize
Allow: /time
Allow: /mysetup
Allow: /login
Allow: /newuser
Allow: /openapi.json
Allow: /docs
Allow: /getdefaults
`)
	})
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodPost) {
			return
		}
		handleLogin(w, r, authenticator, version)
	})
	mux.HandleFunc("/login/google", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodPost) {
			return
		}
		handleLoginWithGoogle(w, r, authenticator, version, googleClientID)
	})
	mux.HandleFunc("/newuser", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodPost) {
			return
		}
		handleNewUser(w, r, authenticator, adminToken)
	})
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		loginName, ok := authenticatedUser(w, r, authenticator)
		if !ok {
			return
		}
		writeJSON(w, http.StatusOK, struct {
			LoginName string `json:"loginname"`
		}{LoginName: loginName})
	})
	mux.HandleFunc("/users", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		handleUsers(w, r, authenticator)
	})
	mux.HandleFunc("POST /authorize", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodPost) {
			return
		}
		handleAuthorize(w, r, authenticator, store)
	})
	mux.HandleFunc("DELETE /authorize", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodDelete) {
			return
		}
		handleDeauthorize(w, r, authenticator, store)
	})
	mux.HandleFunc("/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.WriteString(w, openAPISpec)
	})
	mux.HandleFunc("/docs", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, swaggerPage)
	})
	mux.HandleFunc("GET /getdefaults", func(w http.ResponseWriter, r *http.Request) {
		topic := r.URL.Query().Get("topic")
		if !fs.ValidPath(topic) || strings.Contains(topic, "/") {
			http.Error(w, "topic query parameter is required and must be a single path segment", http.StatusBadRequest)
			return
		}
		data, err := defaults.Files.ReadFile(topic + "/common.json")
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				http.NotFound(w, r)
				return
			}
			log.Printf("read defaults for topic %q: %v", topic, err)
			http.Error(w, "could not read defaults", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("/db", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		token := ""
		fields := strings.Fields(r.Header.Get("Authorization"))
		if len(fields) == 2 && strings.EqualFold(fields[0], "Bearer") {
			token = fields[1]
		}
		if token == "" {
			token = strings.TrimSpace(r.Header.Get("AccesToken"))
		}
		if token == "" {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			decoder := json.NewDecoder(r.Body)
			decoder.DisallowUnknownFields()

			var request struct {
				Token string `json:"token"`
			}
			if err := decoder.Decode(&request); err != nil {
				http.Error(w, "invalid JSON request", http.StatusBadRequest)
				return
			}
			token = request.Token
		}
		if token == "" || !secureTokenEqual(token, adminToken) {
			writeUnauthorized(w)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, store.DumpDB())
	})
	mux.HandleFunc("/addkey", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodPost) {
			return
		}
		handleAddKey(w, r, authenticator, store)
	})
	mux.HandleFunc("/delete", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodDelete) {
			return
		}
		handleDeleteKey(w, r, authenticator, store)
	})
	mux.HandleFunc("/update", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodPatch) {
			return
		}
		handleUpdateKey(w, r, authenticator, store)
	})
	mux.HandleFunc("/get", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		handleGetKey(w, r, authenticator, store)
	})
	mux.HandleFunc("/getdatastore", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		handleGetDatastore(w, r, authenticator, store)
	})
	mux.HandleFunc("GET /setupdatastore", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		handleGetSetupDatastore(w, r, authenticator, store)
	})
	mux.HandleFunc("POST /setupdatastore", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodPost) {
			return
		}
		handleSetupDatastore(w, r, authenticator, store)
	})
	mux.HandleFunc("/keysindatastore", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		handleKeysInDatastore(w, r, authenticator, store)
	})
	mux.HandleFunc("POST /rename", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodPost) {
			return
		}
		handleRenameKey(w, r, authenticator, store)
	})
	mux.HandleFunc("GET /getdatastorews", func(w http.ResponseWriter, r *http.Request) {
		handleDatastoreWS(w, r, authenticator, store)
	})
	mux.HandleFunc("GET /settings", func(w http.ResponseWriter, r *http.Request) {
		handleGetSettings(w, r, authenticator, settingsFile, googleClientID)
	})
	mux.HandleFunc("POST /settings", func(w http.ResponseWriter, r *http.Request) {
		handlePostSettings(w, r, settingsFile, authenticator, store)
	})
	mux.HandleFunc("GET /refresh", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		if _, ok := authenticatedUser(w, r, authenticator); !ok {
			return
		}
		handleRefreshSettings(w, r, settingsFile, store)
	})
	mux.HandleFunc("POST /datastore/access", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodPost) {
			return
		}
		handleUpdateAccess(w, r, settingsFile, adminToken, store)
	})
	mux.HandleFunc("GET /datastore/access", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodGet) {
			return
		}
		handleGetAccess(w, r, authenticator, store)
	})

	return withRequestLogging(mux, store)
}

func withRequestLogging(next http.Handler, store Datastore) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if store == nil || !store.IsLogRequests() {
			next.ServeHTTP(w, r)
			return
		}
		// Never log request or response bodies. They can contain passwords, admin
		// tokens, bearer tokens, datastore values, or Google ID tokens.
		rw := &responseLogger{ResponseWriter: w}
		next.ServeHTTP(rw, r)
		log.Printf("request: method=%s path=%s query=%s remote=%s ua=%s ct=%s clen=%d body=%s status=%d resp=%s",
			r.Method, r.URL.Path, redactQuery(r.URL), r.RemoteAddr, r.UserAgent(),
			r.Header.Get("Content-Type"), r.ContentLength, "[REDACTED]", rw.status, "[REDACTED]")
	})
}

func redactQuery(u *url.URL) string {
	query := u.Query()
	for _, key := range []string{"token", "access_token", "id_token", "password", "secret", "api_key"} {
		if query.Has(key) {
			query.Set(key, "[REDACTED]")
		}
	}
	return query.Encode()
}

type responseLogger struct {
	http.ResponseWriter
	status      int
	captureBody bool
	body        bytes.Buffer
}

func (rl *responseLogger) WriteHeader(code int) {
	rl.status = code
	rl.ResponseWriter.WriteHeader(code)
}

func (rl *responseLogger) Write(b []byte) (int, error) {
	if rl.captureBody {
		rl.body.Write(b)
	}
	return rl.ResponseWriter.Write(b)
}

func (rl *responseLogger) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := rl.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("underlying writer does not support hijacking")
	}
	return hj.Hijack()
}

type cachedSettings struct {
	data    map[string]any
	modTime time.Time
}

var settingsCache = struct {
	mu   sync.RWMutex
	data map[string]*cachedSettings
}{data: make(map[string]*cachedSettings)}

func readSettingsCached(path string) (map[string]any, error) {
	settingsCache.mu.RLock()
	cached, ok := settingsCache.data[path]
	settingsCache.mu.RUnlock()
	if ok {
		info, err := os.Stat(path)
		if err == nil && info.ModTime().Equal(cached.modTime) {
			return cached.data, nil
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, err
	}
	info, _ := os.Stat(path)
	settingsCache.mu.Lock()
	settingsCache.data[path] = &cachedSettings{data: settings, modTime: info.ModTime()}
	settingsCache.mu.Unlock()
	return settings, nil
}

func invalidateSettingsCache(path string) {
	settingsCache.mu.Lock()
	delete(settingsCache.data, path)
	settingsCache.mu.Unlock()
}

func handleNewUser(w http.ResponseWriter, r *http.Request, authenticator Authenticator, adminToken string) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request struct {
		Token    string `json:"token"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}
	if request.Token == "" || strings.TrimSpace(request.Username) == "" || request.Password == "" {
		http.Error(w, "token, username, and password are required", http.StatusBadRequest)
		return
	}
	if !secureTokenEqual(request.Token, adminToken) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	if err := authenticator.AddUser(request.Username, request.Password); errors.Is(err, auth.ErrInvalidNewUser) {
		http.Error(w, "invalid username or password", http.StatusBadRequest)
		return
	} else if errors.Is(err, auth.ErrUserExists) {
		http.Error(w, "username already exists", http.StatusConflict)
		return
	} else if err != nil {
		log.Printf("create user: %v", err)
		http.Error(w, "could not create user", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		Username string `json:"username"`
	}{Username: strings.TrimSpace(request.Username)})
}

func requireGET(w http.ResponseWriter, r *http.Request) bool {
	return requireMethod(w, r, http.MethodGet)
}

func requireMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method == method {
		return true
	}
	w.Header().Set("Allow", method)
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	return false
}

func handleAddKey(w http.ResponseWriter, r *http.Request, authenticator Authenticator, store Datastore) {
	loginName, ok := authenticatedUser(w, r, authenticator)
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request struct {
		Datastore string `json:"datastore"`
		Key       string `json:"key"`
		Value     string `json:"value"`
		ID        string `json:"id,omitempty"`
	}
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}
	if request.Datastore == "" || request.Key == "" || request.Value == "" {
		http.Error(w, "datastore, key, and value are required", http.StatusBadRequest)
		return
	}

	count, err := store.AddKey(request.Datastore, loginName, request.Key, request.Value, request.ID)
	if err != nil {
		switch err {
		case datastore.ErrKeyAlreadyExists, datastore.ErrValueAlreadyExists, datastore.ErrKeyValueAlreadyExists:
			http.Error(w, err.Error(), http.StatusConflict)
			return
		default:
			log.Printf("add key: %v", err)
			http.Error(w, "could not store key", http.StatusInternalServerError)
			return
		}
	}
	writeJSON(w, http.StatusCreated, struct {
		Count int `json:"count"`
	}{Count: count})
}

func handleDeleteKey(w http.ResponseWriter, r *http.Request, authenticator Authenticator, store Datastore) {
	loginName, ok := authenticatedUser(w, r, authenticator)
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request struct {
		Datastore string `json:"datastore"`
		Key       string `json:"key"`
		ID        string `json:"id"`
	}
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}
	if request.Datastore == "" || (request.Key == "" && request.ID == "") {
		http.Error(w, "datastore and either key or id are required", http.StatusBadRequest)
		return
	}

	var deleted int
	var err error
	if request.ID != "" {
		deleted, err = store.DeleteID(request.Datastore, loginName, request.ID)
	} else {
		deleted, err = store.DeleteKey(request.Datastore, loginName, request.Key)
	}
	if err != nil {
		log.Printf("delete key: %v", err)
		http.Error(w, "could not delete key", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Deleted int `json:"deleted"`
	}{Deleted: deleted})
}

func handleUpdateKey(w http.ResponseWriter, r *http.Request, authenticator Authenticator, store Datastore) {
	loginName, ok := authenticatedUser(w, r, authenticator)
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request struct {
		Datastore string `json:"datastore"`
		Key       string `json:"key"`
		Value     string `json:"value"`
	}
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}
	if request.Datastore == "" || request.Key == "" || request.Value == "" {
		http.Error(w, "datastore, key, and value are required", http.StatusBadRequest)
		return
	}

	updated, err := store.UpdateKey(request.Datastore, loginName, request.Key, request.Value)
	if err != nil {
		log.Printf("update key: %v", err)
		http.Error(w, "could not update key", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Updated int `json:"updated"`
	}{Updated: updated})
}

func handleGetKey(w http.ResponseWriter, r *http.Request, authenticator Authenticator, store Datastore) {
	loginName, ok := authenticatedUser(w, r, authenticator)
	if !ok {
		return
	}

	datastoreName := r.URL.Query().Get("datastore")
	key := r.URL.Query().Get("key")
	if datastoreName == "" || key == "" {
		http.Error(w, "datastore and key query parameters are required", http.StatusBadRequest)
		return
	}

	matches, err := store.GetKey(datastoreName, loginName, key)
	if err != nil {
		log.Printf("get key: %v", err)
		http.Error(w, "could not read key", http.StatusInternalServerError)
		return
	}
	values := make([]string, 0, len(matches))
	for _, m := range matches {
		values = append(values, m.Value)
	}
	writeJSON(w, http.StatusOK, struct {
		Values []string `json:"values"`
	}{Values: values})
}

func handleGetDatastore(w http.ResponseWriter, r *http.Request, authenticator Authenticator, store Datastore) {
	loginName, ok := authenticatedUser(w, r, authenticator)
	if !ok {
		return
	}

	datastoreName := r.URL.Query().Get("datastore")
	if datastoreName == "" {
		http.Error(w, "datastore query parameter is required", http.StatusBadRequest)
		return
	}

	records, err := store.GetDatastore(datastoreName, loginName)
	if err != nil {
		log.Printf("get datastore: %v", err)
		http.Error(w, "could not read datastore", http.StatusInternalServerError)
		return
	}
	rules, err := store.GetRules(datastoreName, loginName)
	if err != nil {
		log.Printf("get rules: %v", err)
		http.Error(w, "could not read datastore rules", http.StatusInternalServerError)
		return
	}
	if records == nil {
		records = []datastore.Record{}
	}
	writeJSON(w, http.StatusOK, struct {
		Datastore string             `json:"datastore"`
		Rules     datastore.Rules    `json:"rules"`
		Records   []datastore.Record `json:"records"`
	}{Datastore: datastoreName, Rules: rules, Records: records})
}

func handleSetupDatastore(w http.ResponseWriter, r *http.Request, authenticator Authenticator, store Datastore) {
	loginName, ok := authenticatedUser(w, r, authenticator)
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request struct {
		Datastore      string `json:"datastore"`
		KeyUnique      bool   `json:"key_unique"`
		ValueUnique    bool   `json:"value_unique"`
		KeyValueUnique bool   `json:"key_value_unique"`
	}
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}
	if request.Datastore == "" {
		http.Error(w, "datastore is required", http.StatusBadRequest)
		return
	}

	rules := datastore.Rules{
		KeyUnique:      request.KeyUnique,
		ValueUnique:    request.ValueUnique,
		KeyValueUnique: request.KeyValueUnique,
	}
	if err := store.SetupDatastore(request.Datastore, loginName, rules); err != nil {
		log.Printf("setup datastore: %v", err)
		http.Error(w, "could not setup datastore", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Datastore string          `json:"datastore"`
		Rules     datastore.Rules `json:"rules"`
	}{Datastore: request.Datastore, Rules: rules})
}

func handleGetSetupDatastore(w http.ResponseWriter, r *http.Request, authenticator Authenticator, store Datastore) {
	loginName, ok := authenticatedUser(w, r, authenticator)
	if !ok {
		return
	}

	datastoreName := r.URL.Query().Get("datastore")
	if datastoreName == "" {
		http.Error(w, "datastore query parameter is required", http.StatusBadRequest)
		return
	}

	rules, err := store.GetRules(datastoreName, loginName)
	if err != nil {
		log.Printf("get rules: %v", err)
		http.Error(w, "could not read datastore rules", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, struct {
		Datastore string          `json:"datastore"`
		Rules     datastore.Rules `json:"rules"`
	}{Datastore: datastoreName, Rules: rules})
}

func handleKeysInDatastore(w http.ResponseWriter, r *http.Request, authenticator Authenticator, store Datastore) {
	loginName, ok := authenticatedUser(w, r, authenticator)
	if !ok {
		return
	}

	datastoreName := r.URL.Query().Get("datastore")
	if datastoreName == "" {
		http.Error(w, "datastore query parameter is required", http.StatusBadRequest)
		return
	}

	keys, err := store.GetKeys(datastoreName, loginName)
	if err != nil {
		log.Printf("get keys: %v", err)
		http.Error(w, "could not read keys", http.StatusInternalServerError)
		return
	}
	if keys == nil {
		keys = []string{}
	}
	writeJSON(w, http.StatusOK, struct {
		Datastore string   `json:"datastore"`
		Keys      []string `json:"keys"`
	}{Datastore: datastoreName, Keys: keys})
}

func handleRenameKey(w http.ResponseWriter, r *http.Request, authenticator Authenticator, store Datastore) {
	loginName, ok := authenticatedUser(w, r, authenticator)
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request struct {
		Datastore string `json:"datastore"`
		OldKey    string `json:"old_key"`
		NewKey    string `json:"new_key"`
	}
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}
	if request.Datastore == "" || request.OldKey == "" || request.NewKey == "" {
		http.Error(w, "datastore, old_key, and new_key are required", http.StatusBadRequest)
		return
	}

	updated, err := store.RenameKey(request.Datastore, loginName, request.OldKey, request.NewKey)
	if err != nil {
		switch err.Error() {
		case "new key already exists":
			http.Error(w, err.Error(), http.StatusConflict)
			return
		case "write access denied":
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		default:
			log.Printf("rename key: %v", err)
			http.Error(w, "could not rename key", http.StatusInternalServerError)
			return
		}
	}
	writeJSON(w, http.StatusOK, struct {
		Updated int `json:"updated"`
	}{Updated: updated})
}

func handleGetSettings(w http.ResponseWriter, r *http.Request, authenticator Authenticator, settingsFile string, googleClientID string) {
	if _, ok := authenticatedUser(w, r, authenticator); !ok {
		return
	}
	settings, err := readSettingsCached(settingsFile)
	if err != nil {
		log.Printf("read settings: %v", err)
		http.Error(w, "could not read settings", http.StatusInternalServerError)
		return
	}
	// The effective Google client ID comes from config (env override), which may differ
	// from the value stored in the settings file. Serve the effective value so clients
	// (e.g. Android) receive the same ID the server verifies tokens against.
	if googleClientID != "" {
		settings["google_client_id"] = googleClientID
	}
	writeJSON(w, http.StatusOK, settings)
}

func handlePostSettings(w http.ResponseWriter, r *http.Request, settingsFile string, authenticator Authenticator, store Datastore) {
	if _, ok := authenticatedUser(w, r, authenticator); !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var updates struct {
		Port           *int    `json:"port"`
		AdminURL       *string `json:"admin_url"`
		UpstreamAddr   *string `json:"upstream_addr"`
		UpstreamID     *string `json:"upstream_id"`
		LogRequests    *bool   `json:"log_requests"`
		LogResponse    *bool   `json:"log_response"`
		Web            *string `json:"web"`
		GoogleClientID *string `json:"google_client_id"`
	}
	if err := decoder.Decode(&updates); err != nil {
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}

	settings, err := readSettingsCached(settingsFile)
	if err != nil {
		log.Printf("read settings: %v", err)
		http.Error(w, "could not read settings", http.StatusInternalServerError)
		return
	}
	changed := false

	if updates.Port != nil {
		if *updates.Port < 1 || *updates.Port > 65535 {
			http.Error(w, "invalid port", http.StatusBadRequest)
			return
		}
		if _, ok := settings["port"].(float64); !ok || int(settings["port"].(float64)) != *updates.Port {
			settings["port"] = *updates.Port
			changed = true
		}
	}
	if updates.AdminURL != nil {
		if settings["admin_url"] != *updates.AdminURL {
			settings["admin_url"] = *updates.AdminURL
			changed = true
		}
	}
	if updates.UpstreamAddr != nil {
		if settings["upstream_addr"] != *updates.UpstreamAddr {
			settings["upstream_addr"] = *updates.UpstreamAddr
			changed = true
		}
	}
	if updates.UpstreamID != nil {
		if settings["upstream_id"] != *updates.UpstreamID {
			settings["upstream_id"] = *updates.UpstreamID
			changed = true
		}
	}
	if updates.LogRequests != nil {
		if settings["log_requests"] != *updates.LogRequests {
			settings["log_requests"] = *updates.LogRequests
			store.SetLogRequests(*updates.LogRequests)
			changed = true
		}
	}
	if updates.LogResponse != nil {
		if settings["log_response"] != *updates.LogResponse {
			settings["log_response"] = *updates.LogResponse
			store.SetLogResponse(*updates.LogResponse)
			changed = true
		}
	}
	if updates.Web != nil {
		if settings["web"] != *updates.Web {
			settings["web"] = *updates.Web
			changed = true
		}
	}
	if updates.GoogleClientID != nil {
		if settings["google_client_id"] != *updates.GoogleClientID {
			settings["google_client_id"] = *updates.GoogleClientID
			changed = true
		}
	}

	if !changed {
		writeJSON(w, http.StatusOK, settings)
		return
	}

	backupName := fmt.Sprintf("%s.%s", settingsFile, time.Now().UTC().Format("20060102-150405"))
	if err := copyFile(settingsFile, backupName); err != nil {
		log.Printf("backup settings: %v", err)
		http.Error(w, "could not backup settings", http.StatusInternalServerError)
		return
	}

	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		log.Printf("encode settings: %v", err)
		http.Error(w, "could not encode settings", http.StatusInternalServerError)
		return
	}
	out = append(out, '\n')
	if err := os.WriteFile(settingsFile, out, 0600); err != nil {
		log.Printf("write settings: %v", err)
		http.Error(w, "could not write settings", http.StatusInternalServerError)
		return
	}
	invalidateSettingsCache(settingsFile)

	writeJSON(w, http.StatusOK, settings)
}

func handleRefreshSettings(w http.ResponseWriter, r *http.Request, settingsFile string, store Datastore) {
	invalidateSettingsCache(settingsFile)
	if store != nil {
		store.InvalidateCache()
	}
	writeJSON(w, http.StatusOK, struct {
		Status string `json:"status"`
	}{Status: "refreshed"})
}

func handleUpdateAccess(w http.ResponseWriter, r *http.Request, settingsFile string, adminToken string, store Datastore) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request struct {
		Token     string   `json:"token"`
		Datastore string   `json:"datastore"`
		Read      []string `json:"read"`
		Write     []string `json:"write"`
	}
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}
	if request.Token == "" || request.Datastore == "" {
		http.Error(w, "token and datastore are required", http.StatusBadRequest)
		return
	}
	if !secureTokenEqual(request.Token, adminToken) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	if err := store.UpdateAccess(request.Datastore, request.Read, request.Write); err != nil {
		log.Printf("update access: %v", err)
		http.Error(w, "could not update access", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Datastore string   `json:"datastore"`
		Read      []string `json:"read"`
		Write     []string `json:"write"`
	}{Datastore: request.Datastore, Read: request.Read, Write: request.Write})
}

func handleGetAccess(w http.ResponseWriter, r *http.Request, authenticator Authenticator, store Datastore) {
	loginName, ok := authenticatedUser(w, r, authenticator)
	if !ok {
		return
	}
	datastore := strings.TrimSpace(r.URL.Query().Get("datastore"))
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if datastore == "" {
		http.Error(w, "datastore query parameter is required", http.StatusBadRequest)
		return
	}
	read, write, err := store.GetAccess(datastore, key, loginName)
	if err != nil {
		log.Printf("get access: %v", err)
		http.Error(w, "could not get access", http.StatusInternalServerError)
		return
	}
	if read == nil {
		read = []string{}
	}
	if write == nil {
		write = []string{}
	}
	writeJSON(w, http.StatusOK, struct {
		Datastore string   `json:"datastore"`
		Read      []string `json:"read"`
		Write     []string `json:"write"`
	}{Datastore: datastore, Read: read, Write: write})
}

func handleUsers(w http.ResponseWriter, r *http.Request, authenticator Authenticator) {
	if _, ok := authenticatedUser(w, r, authenticator); !ok {
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Users []string `json:"users"`
	}{Users: authenticator.ListUsers()})
}

func handleAuthorize(w http.ResponseWriter, r *http.Request, authenticator Authenticator, store Datastore) {
	if _, ok := authenticatedUser(w, r, authenticator); !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request struct {
		Datastore string `json:"datastore"`
		List      string `json:"list"`
		Key       string `json:"key"`
		User      string `json:"user"`
		Read      bool   `json:"read"`
		Write     bool   `json:"write"`
	}
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}

	datastoreName := strings.TrimSpace(request.Datastore)
	if datastoreName == "" {
		datastoreName = strings.TrimSpace(request.List)
	}
	key := strings.TrimSpace(request.Key)
	user := strings.TrimSpace(request.User)
	if datastoreName == "" || user == "" {
		http.Error(w, "datastore and user are required", http.StatusBadRequest)
		return
	}
	if !request.Read && !request.Write {
		http.Error(w, "at least one of read or write must be requested", http.StatusBadRequest)
		return
	}

	if err := store.Authorize(datastoreName, key, user, request.Read, request.Write); err != nil {
		log.Printf("authorize: %v", err)
		http.Error(w, "could not authorize user", http.StatusInternalServerError)
		return
	}
	if key != "" {
		loginName, _ := authenticatedUser(w, r, authenticator)
		if err := store.ShareKey(datastoreName, loginName, key, user, request.Read, request.Write); err != nil {
			log.Printf("share key: %v", err)
		}
	}
	writeJSON(w, http.StatusOK, struct {
		Datastore string `json:"datastore"`
		Key       string `json:"key"`
		User      string `json:"user"`
		Read      bool   `json:"read"`
		Write     bool   `json:"write"`
	}{Datastore: datastoreName, Key: key, User: user, Read: request.Read, Write: request.Write})
}

func handleDeauthorize(w http.ResponseWriter, r *http.Request, authenticator Authenticator, store Datastore) {
	if _, ok := authenticatedUser(w, r, authenticator); !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request struct {
		Datastore string `json:"datastore"`
		List      string `json:"list"`
		Key       string `json:"key"`
		User      string `json:"user"`
	}
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}

	datastoreName := strings.TrimSpace(request.Datastore)
	if datastoreName == "" {
		datastoreName = strings.TrimSpace(request.List)
	}
	key := strings.TrimSpace(request.Key)
	user := strings.TrimSpace(request.User)
	if datastoreName == "" || user == "" {
		http.Error(w, "datastore and user are required", http.StatusBadRequest)
		return
	}

	if err := store.Deauthorize(datastoreName, key, user); err != nil {
		log.Printf("deauthorize: %v", err)
		http.Error(w, "could not deauthorize user", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Datastore string `json:"datastore"`
		Key       string `json:"key"`
		User      string `json:"user"`
	}{Datastore: datastoreName, Key: key, User: user})
}

var wsUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin == "" {
			return true
		}
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return false
		}
		return strings.EqualFold(parsed.Host, r.Host)
	},
}

func handleDatastoreWS(w http.ResponseWriter, r *http.Request, authenticator Authenticator, store Datastore) {
	token := ""
	fields := strings.Fields(r.Header.Get("Authorization"))
	if len(fields) == 2 && strings.EqualFold(fields[0], "Bearer") {
		token = fields[1]
	}
	if token == "" {
		token = strings.TrimSpace(r.Header.Get("AccesToken"))
	}
	if token == "" {
		token = r.URL.Query().Get("token")
	}
	if token == "" {
		http.Error(w, "authorization required", http.StatusUnauthorized)
		return
	}
	loginName, err := authenticator.WhoAmI(token)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidToken) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		log.Printf("validate access token: %v", err)
		http.Error(w, "could not validate access token", http.StatusInternalServerError)
		return
	}

	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("websocket upgrade: %v", err)
		return
	}
	defer conn.Close()

	events := store.Subscribe()
	defer store.Unsubscribe(events)

	for {
		select {
		case event, ok := <-events:
			if !ok {
				return
			}
			if event.Owner != "" && event.Owner != loginName {
				read, _, _ := store.GetAccess(event.Datastore, event.Key, loginName)
				allowed := false
				for _, u := range read {
					if u == loginName {
						allowed = true
						break
					}
				}
				if !allowed {
					continue
				}
			}
			if err := conn.WriteJSON(event); err != nil {
				log.Printf("websocket write: %v", err)
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}

func handleLogin(w http.ResponseWriter, r *http.Request, authenticator Authenticator, version string) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request struct {
		LoginName string `json:"loginname"`
		Password  string `json:"password"`
	}
	if err := decoder.Decode(&request); err != nil {
		log.Printf("login: invalid JSON request: %v", err)
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		log.Printf("login: request must contain one JSON object: %v", err)
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(request.LoginName) == "" || request.Password == "" {
		log.Printf("login: loginname and password are required")
		http.Error(w, "loginname and password are required", http.StatusBadRequest)
		return
	}

	token, err := authenticator.Login(request.LoginName, request.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		log.Printf("login failed: invalid credentials for %q", request.LoginName)
		writeUnauthorized(w)
		return
	}
	if errors.Is(err, auth.ErrNoUsersConfigured) {
		http.Error(w, "no login accounts are configured", http.StatusServiceUnavailable)
		return
	}
	if err != nil {
		log.Printf("issue access token: %v", err)
		http.Error(w, "could not issue access token", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		AccessToken string `json:"AccesToken"`
		Version     string `json:"Version"`
	}{AccessToken: token, Version: version})
}

func handleLoginWithGoogle(w http.ResponseWriter, r *http.Request, authenticator Authenticator, version string, googleClientID string) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request struct {
		IDToken string `json:"id_token"`
	}
	if err := decoder.Decode(&request); err != nil {
		log.Printf("login with google: invalid JSON request: %v", err)
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		log.Printf("login with google: request must contain one JSON object: %v", err)
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}
	if request.IDToken == "" {
		log.Printf("login with google: id_token is required")
		http.Error(w, "id_token is required", http.StatusBadRequest)
		return
	}

	token, err := authenticator.LoginWithGoogle(r.Context(), request.IDToken, googleClientID)
	if errors.Is(err, auth.ErrInvalidGoogleToken) {
		log.Printf("login with google failed: invalid token: %v", err)
		writeUnauthorized(w)
		return
	}
	if err != nil {
		log.Printf("issue access token via Google: %v", err)
		http.Error(w, "could not issue access token", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		AccessToken string `json:"AccesToken"`
		Version     string `json:"Version"`
	}{AccessToken: token, Version: version})
}

func authenticatedUser(w http.ResponseWriter, r *http.Request, authenticator Authenticator) (string, bool) {
	token := ""
	fields := strings.Fields(r.Header.Get("Authorization"))
	if len(fields) == 2 && strings.EqualFold(fields[0], "Bearer") {
		token = fields[1]
	}
	if token == "" {
		token = strings.TrimSpace(r.Header.Get("AccesToken"))
	}
	if token == "" {
		writeUnauthorized(w)
		return "", false
	}
	loginName, err := authenticator.WhoAmI(token)
	if errors.Is(err, auth.ErrInvalidToken) {
		writeUnauthorized(w)
		return "", false
	}
	if err != nil {
		log.Printf("validate access token: %v", err)
		http.Error(w, "could not validate access token", http.StatusInternalServerError)
		return "", false
	}
	return loginName, true
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

func secureTokenEqual(got, expected string) bool {
	if expected == "" {
		return false
	}
	gotHash := sha256.Sum256([]byte(got))
	expectedHash := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(gotHash[:], expectedHash[:]) == 1
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write JSON response: %v", err)
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}
