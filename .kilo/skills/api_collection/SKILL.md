---
name: api_collection
description: How to use the api_collection Go project programmatically (auth, datastore, apisix services and the HTTP handler) and from another application via its HTTP endpoints, authentication, and WebSocket stream.
---

# Skill: Using api_collection Services and Endpoints

This skill explains how to use the `api_collection` Go project:

- **Programmatically** — the three Go services (`internal/auth`, `internal/datastore`, `internal/apisix`) plus the HTTP handler (`internal/httpapi`)
- **From another application** — calling HTTP endpoints, authentication, token acquisition, and calling protected endpoints

All services are wired together in `cmd/api-collection/main.go`.

---

## 1. Auth Service

Package: `api_collection/internal/auth`

### Construct
```go
service, err := auth.NewService(loginFile string, tokenDir string)
```
- `loginFile` — path to `logins.json` (bcrypt hashes keyed by username)
- `tokenDir` — directory for on-disk token records

### Methods

| Method | Signature | Description |
|--------|-----------|-------------|
| `Login` | `(loginName, password string) (string, error)` | Validate credentials and return a bearer token. Reuses an existing unexpired token if one exists for the user; otherwise generates a new one. Returns `ErrNoUsersConfigured` when no accounts exist. |
| `WhoAmI` | `(token string) (string, error)` | Validate a token and return the associated username. Returns `ErrInvalidToken` for missing/expired/invalid tokens. |
| `AddUser` | `(loginName, password string) error` | Create a new account. Requires the local admin token when called over HTTP (`/newuser`). Returns `ErrInvalidNewUser` or `ErrUserExists`. |

### Errors
- `ErrInvalidCredentials` — bad username/password
- `ErrInvalidToken` — missing, invalid, or expired token
- `ErrNoUsersConfigured` — no accounts exist yet
- `ErrInvalidNewUser` — invalid account request
- `ErrUserExists` — username already taken

### Example
```go
token, err := service.Login("alice", "secret")
if err != nil {
    // handle ErrInvalidCredentials / ErrNoUsersConfigured
}
loginName, err := service.WhoAmI(token)
// loginName == "alice"
```

---

## 2. Datastore Service

Package: `api_collection/internal/datastore`

### Construct
```go
service, err := datastore.NewService(dir string)
```
- `dir` — directory where per-datastore JSON files are stored (created if missing)

### Methods

| Method | Signature | Description |
|--------|-----------|-------------|
| `AddKey` | `(datastore, loginName, key, value string) (int, error)` | Store a record. On first access, loginName is added to both read and write access lists. Requires write access. Returns the count of records now existing for that key. Enforces uniqueness rules configured via `SetupDatastore`. Returns `ErrKeyAlreadyExists`, `ErrValueAlreadyExists`, or `ErrKeyValueAlreadyExists` on violation. |
| `DeleteKey` | `(datastore, loginName, key string) (int, error)` | Remove all records matching `key`. Requires write access. Returns the number deleted. |
| `GetKey` | `(datastore, loginName, key string) ([]Record, error)` | Return all records matching `key`. Requires read access. On first access to a datastore with no access control, loginName is added to both read and write lists. |
| `GetDatastore` | `(datastore, loginName string) ([]Record, error)` | Return all records in a datastore. Requires read access. On first access to a datastore with no access control, loginName is added to both read and write lists. |
| `GetKeys` | `(datastore, loginName string) ([]string, error)` | Return all unique keys in a datastore. Requires read access. |
| `SetupDatastore` | `(datastore, loginName string, rules Rules) error` | Configure uniqueness rules for a datastore. Requires write access. On first access, loginName is added to both read and write access lists. |
| `GetRules` | `(datastore, loginName string) (Rules, error)` | Return configured rules for a datastore. Requires read access. |
| `Subscribe` | `() chan Event` | Subscribe to add/delete events (used by the WebSocket endpoint). |
| `Unsubscribe` | `(ch chan Event)` | Unsubscribe and close the channel. |
| `SetLogRequests` | `(enabled bool)` | Enable or disable logging of all datastore requests (add, delete, get, getdatastore, getkeys, setup). |
| `IsLogRequests` | `() bool` | Return whether request logging is enabled. |
| `InvalidateCache` | `()` | Clear the in-memory datastore cache (forces disk reload on next read). |

### Access control

Each datastore JSON file includes `read` and `write` arrays of login names:
- **First access:** When a user first accesses a datastore, they are added to both `read` and `write` lists.
- **Read operations** (`GetKey`, `GetDatastore`, `GetKeys`, `GetRules`) require the user to be in `read`.
- **Write operations** (`AddKey`, `DeleteKey`, `DeleteID`, `UpdateKey`, `SetupDatastore`) require the user to be in `write`.
- If a datastore file exists with empty `read`/`write` lists (legacy file), the first reader is added to both lists.

### Types

```go
type Record struct {
    ID      string    `json:"id"`
    Key     string    `json:"key"`
    Value   string    `json:"value"`
    AddedAt time.Time `json:"added_at"`
}

type Rules struct {
    KeyUnique      bool `json:"key_unique"`
    ValueUnique    bool `json:"value_unique"`
    KeyValueUnique bool `json:"key_value_unique"`
}

type Event struct {
    Action    string    `json:"action"` // "add" or "delete"
    Datastore string    `json:"datastore"`
    Key       string    `json:"key"`
    Value     string    `json:"value"`
    ID        string    `json:"id"`
    AddedAt   time.Time `json:"added_at"`
}
```

### Example
```go
rules := datastore.Rules{KeyUnique: true, KeyValueUnique: true}
err := service.SetupDatastore("app", "alice", rules)

count, err := service.AddKey("app", "alice", "color", "blue")
// count == 1
count, err = service.AddKey("app", "alice", "color", "red")
// returns ErrKeyAlreadyExists

records, err := service.GetDatastore("app", "alice")
// records[0].Key == "color", records[0].Value == "blue"

deleted, err := service.DeleteKey("app", "alice", "color")
// deleted == 1

// WebSocket subscription
events := service.Subscribe()
go func() {
    for event := range events {
        // handle add/delete events
    }
}()
defer service.Unsubscribe(events)
```

---

## 3. APISIX Client Service

Package: `api_collection/internal/apisix`

### Types

```go
type Route struct {
    ID         string `json:"id"`
    Name       string `json:"name"`
    URI        string `json:"uri"`
    UpstreamID string `json:"upstream_id"`
}

type Upstream struct {
    ID    string            `json:"id"`
    Name  string            `json:"name"`
    Nodes map[string]int    `json:"nodes"`
}

type Client struct {
    Upstream     string   // APISIX admin URL (e.g. http://192.168.100.227:9180/apisix/admin)
    UpstreamID   string   // shared upstream resource ID
    UpstreamAddr string   // detected local address
    APIKey       string   // APISIX admin API key
    Routes       []Route  // routes to sync
}
```

### Methods

| Method | Signature | Description |
|--------|-----------|-------------|
| `SyncUpstream` | `() error` | PUT the shared upstream to APISIX with the local address as a node. |
| `SyncRoute` | `(route Route) error` | PUT a route to APISIX pointing to the shared upstream. |

### Example
```go
client := apisix.Client{
    Upstream:     "http://192.168.100.227:9180/apisix/admin",
    UpstreamID:   "go-time-upstream",
    UpstreamAddr: "http://192.168.100.10:8080",
    APIKey:       "test-key",
}

err := client.SyncUpstream()
err = client.SyncRoute(apisix.Route{
    ID:         "go-time-time",
    Name:       "go-time",
    URI:        "/time",
    UpstreamID: "go-time-upstream",
})
```

---

## 4. HTTP API Handler

Package: `api_collection/internal/httpapi`

### Construct
```go
handler := httpapi.NewHandler(authenticator auth.Authenticator, adminToken string, datastore datastore.Datastore, settingsFile string, webURL string, version string) http.Handler
```

### Endpoints Summary

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| `GET` | `/time` | No | Current UTC time |
| `POST` | `/login` | No | Returns bearer token (`AccesToken`) and server `Version` |
| `POST` | `/newuser` | Admin token | Create an account |
| `GET` | `/whoami` | Bearer | Return logged-in username |
| `GET` | `/docs` | No | Swagger UI |
| `GET` | `/openapi.json` | No | OpenAPI 3.0 spec |
| `GET` | `/getdefaults` | No | Return the embedded defaults file `data/default/<topic>/common.json` for the `topic` query parameter |
| `POST` | `/addkey` | Bearer | Store key/value (returns count) |
| `DELETE` | `/delete` | Bearer | Remove records by `key` (returns deleted count) or by `id` when `id` is supplied |
| `PATCH` | `/update` | Bearer | Update a key's value (returns updated count) |
| `GET` | `/get` | Bearer | Return values for key |
| `GET` | `/getdatastore` | Bearer | Return all records + rules |
| `GET` | `/keysindatastore` | Bearer | Return unique keys |
| `POST` | `/setupdatastore` | Bearer | Configure uniqueness rules |
| `GET` | `/setupdatastore` | Bearer | Return configured rules |
| `GET` | `/getdatastorews` | Bearer | WebSocket stream of add/delete events |
| `GET` | `/settings` | Bearer | Return current runtime settings |
| `POST` | `/settings` | Bearer | Update runtime settings (writes to settings file) |
| `GET` | `/refresh` | No | Force re-read settings from disk and invalidate all caches |
| `POST` | `/datastore/access` | Admin token | Update datastore read/write access lists |

Unsupported methods return `405 Method Not Allowed`.

### Example (testing)
```go
authenticator, _ := auth.NewService(loginFile, tokenDir)
datastoreService, _ := datastore.NewService(dataDir)
handler := httpapi.NewHandler(authenticator, "admin-token", datastoreService, settingsFile, "", "test-version")
http.ListenAndServe(":8080", handler)
```

---

## 5. Authentication (External Application)

All datastore endpoints (`/addkey`, `/delete`, `/get`, `/getdatastore`, `/keysindatastore`, `/setupdatastore`, `/getdatastorews`, `/update`) require a **bearer token**.

### Token format
The token is returned by `/login` in the JSON field `AccesToken` (note the spelling), along with server `Version`:

```json
{
  "AccesToken": "SLwW22kM9j_W4q98FObz_K35mSMvs2sEqr-0EQyH0Yw",
  "Version": "1.0.12"
}
```

### How to send the token

**Option A — Authorization header (recommended):**
```http
Authorization: Bearer <AccesToken>
```

**Option B — AccesToken header:**
```http
AccesToken: <AccesToken>
```

**Option C — WebSocket query parameter (for `/getdatastorews`):**
```
ws://<host>:8080/getdatastorews?token=<AccesToken>
```

### Token reuse
Calling `/login` again with the same credentials while the token is unexpired returns the **same** token. A new token is only generated when the previous one expires (60-minute lifetime). Persisted token files contain a SHA-256 digest, not the token value.

---

## 6. Step-by-Step from Another Application

### Step 0: Ensure an account exists

Before you can log in, at least one account must exist. Accounts are stored in `./data/logins.json` (gitignored).

**Create an account** using the local admin token found in `./data/secrets.json` (field `admin_token`):

```sh
curl -X POST http://localhost:8080/newuser \
  -H 'Content-Type: application/json' \
  -d '{"token":"<admin_token>","username":"myapp","password":"my-secret-password"}'
```

Returns `201 Created` on success, or `409 Conflict` if the user already exists.

### Step 1: Log in to get a token

```sh
curl -X POST http://localhost:8080/login \
  -H 'Content-Type: application/json' \
  -d '{"loginname":"myapp","password":"my-secret-password"}'
```

Response:
```json
{
  "AccesToken": "SLwW22kM9j_W4q98FObz_K35mSMvs2sEqr-0EQyH0Yw"
}
```

### Step 2: Call protected endpoints

Store a key/value pair:
```sh
curl -X POST http://localhost:8080/addkey \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer SLwW22kM9j_W4q98FObz_K35mSMvs2sEqr-0EQyH0Yw' \
  -d '{"datastore":"myapp","key":"color","value":"blue"}'
```
Response: `{"count":1}`

Read values for a key:
```sh
curl 'http://localhost:8080/get?datastore=myapp&key=color' \
  -H 'Authorization: Bearer SLwW22kM9j_W4q98FObz_K35mSMvs2sEqr-0EQyH0Yw'
```
Response: `{"values":["blue"]}`

Delete all records for a key:
```sh
curl -X DELETE http://localhost:8080/delete \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer SLwW22kM9j_W4q98FObz_K35mSMvs2sEqr-0EQyH0Yw' \
  -d '{"datastore":"myapp","key":"color"}'
```
Response: `{"deleted":1}`

Delete a single record by its `id` (supply `id` instead of `key`):
```sh
curl -X DELETE http://localhost:8080/delete \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer SLwW22kM9j_W4q98FObz_K35mSMvs2sEqr-0EQyH0Yw' \
  -d '{"datastore":"myapp","id":"ldCXHVZN5pFlGeW44NBV0w"}'
```
Response: `{"deleted":1}`. When `id` is present it takes precedence over `key`.

---

## 7. Code Examples

### Go
```go
package main

import (
    "bytes"
    "encoding/json"
    "fmt"
    "io"
    "net/http"
)

const baseURL = "http://localhost:8080"

type loginResponse struct {
    AccesToken string `json:"AccesToken"`
    Version    string `json:"Version"`
}

func login(username, password string) (string, error) {
    body, _ := json.Marshal(map[string]string{
        "loginname": username,
        "password":  password,
    })
    resp, err := http.Post(baseURL+"/login", "application/json", bytes.NewReader(body))
    if err != nil {
        return "", err
    }
    defer resp.Body.Close()
    var lr loginResponse
    if err := json.NewDecoder(resp.Body).Decode(&lr); err != nil {
        return "", err
    }
    fmt.Println("Version:", lr.Version)
    return lr.AccesToken, nil
}

func addKey(token, datastore, key, value string) error {
    body, _ := json.Marshal(map[string]string{
        "datastore": datastore,
        "key":       key,
        "value":     value,
    })
    req, _ := http.NewRequest(http.MethodPost, baseURL+"/addkey", bytes.NewReader(body))
    req.Header.Set("Content-Type", "application/json")
    req.Header.Set("Authorization", "Bearer "+token)
    resp, err := http.DefaultClient.Do(req)
    if err != nil {
        return err
    }
    defer resp.Body.Close()
    io.Copy(io.Discard, resp.Body)
    return nil
}

func main() {
    token, err := login("myapp", "my-secret-password")
    if err != nil {
        panic(err)
    }
    fmt.Println("Token:", token)

    if err := addKey(token, "myapp", "color", "blue"); err != nil {
        panic(err)
    }
    fmt.Println("Key added")
}
```

### Python
```python
import requests

BASE_URL = "http://localhost:8080"

def login(username, password):
    resp = requests.post(f"{BASE_URL}/login", json={
        "loginname": username,
        "password": password,
    })
    resp.raise_for_status()
    data = resp.json()
    print("Version:", data.get("Version"))
    return data["AccesToken"]

def add_key(token, datastore, key, value):
    resp = requests.post(f"{BASE_URL}/addkey", json={
        "datastore": datastore,
        "key": key,
        "value": value,
    }, headers={"Authorization": f"Bearer {token}"})
    resp.raise_for_status()
    return resp.json()

token = login("myapp", "my-secret-password")
print("Token:", token)
print(add_key(token, "myapp", "color", "blue"))
```

### curl
```sh
# Login
RESPONSE=$(curl -s -X POST http://localhost:8080/login \
  -H 'Content-Type: application/json' \
  -d '{"loginname":"myapp","password":"my-secret-password"}')
TOKEN=$(echo "$RESPONSE" | jq -r '.AccesToken')
VERSION=$(echo "$RESPONSE" | jq -r '.Version')
echo "Version: $VERSION"

# Use token
curl -X POST http://localhost:8080/addkey \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"datastore":"myapp","key":"color","value":"blue"}'
```

---

## 8. WebSocket Change Stream

`GET /getdatastorews` pushes JSON events for every add/delete on any datastore. Authenticate via `Authorization: Bearer`, `AccesToken` header, or `token` query parameter.

Event format:
```json
{"action":"add","datastore":"app","key":"color","value":"blue","id":"abc123","added_at":"2026-11-27T13:54:00Z"}
{"action":"delete","datastore":"app","key":"color","id":"abc123"}
```

**Python example:**
```python
import websocket
import json

ws = websocket.create_connection(
    "ws://localhost:8080/getdatastorews?token=<AccesToken>"
)
event = json.loads(ws.recv())
print(event)  # {'action': 'add', 'datastore': 'app', 'key': 'color', ...}
ws.close()
```

## 9. Defaults Endpoint

`GET /getdefaults?topic=<topic>` returns the embedded defaults file `data/default/<topic>/common.json` (e.g. `topic=todo` returns `data/default/todo/common.json`). The `topic` must be a single path segment (no `/`, not `.` or `..`); otherwise `400 Bad Request` is returned. A missing file returns `404 Not Found`. No authentication is required.

```sh
curl 'http://localhost:8080/getdefaults?topic=todo'
```

Response: the raw contents of `common.json` served as `application/json`.

## 10. Settings Endpoints

`GET /settings` returns the current runtime settings from `./data/settings.json`. `POST /settings` accepts a JSON object with optional fields (`port`, `admin_url`, `upstream_addr`, `upstream_id`, `log_requests`, `log_response`, `web`), merges them into the settings file, and applies runtime changes (e.g. `log_requests` is applied immediately via `SetLogRequests`).

When `POST /settings` results in an actual change, the previous settings file is saved as `<filename>.<currentdatetime>` (e.g. `data/settings.json.20261127-202456`) before the new file is written. If no field actually changes, the file is left untouched and no backup is made.

Both endpoints require bearer token authentication.

`GET /refresh` forces an immediate re-read of `settings.json` from disk and invalidates both the settings cache and the datastore read cache. Use this after externally modifying `settings.json` to pick up changes without restarting the server. Requires bearer token authentication.

Refresh settings and caches:

```sh
curl 'http://localhost:8080/refresh' \
  -H 'Authorization: Bearer <access-token>'
```

Response:
```json
{"status":"refreshed"}
```

Get current settings:

```sh
curl 'http://localhost:8080/settings' \
  -H 'Authorization: Bearer <access-token>'
```

Response:
```json
{
  "port": 8080,
  "admin_url": "http://192.168.100.227:9180/apisix/admin",
  "upstream_addr": "",
  "upstream_id": "go-time-upstream",
  "log_requests": true,
  "log_response": false,
  "web": "http://localhost:8082/"
}
```

Update `log_requests`:

```sh
curl -X POST 'http://localhost:8080/settings' \
  -H 'Authorization: Bearer <access-token>' \
  -H 'Content-Type: application/json' \
  -d '{"log_requests":true}'
```

Response: the full updated settings object.

Invalid port returns `400 Bad Request`.

---

## 11. Error Responses

| Status | Meaning |
|--------|---------|
| `400` | Malformed request (missing/invalid body or query params) |
| `401` | Missing, invalid, or expired bearer token |
| `405` | Method not allowed for that path |
| `409` | Uniqueness rule violated on `/addkey` (`key_unique`, `value_unique`, or `key_value_unique`) |
| `500` | Internal server error |
| `503` | No login accounts configured yet (on `/login`) |

---

## 12. Configuration

`cmd/api-collection/config.go` loads settings from:

- `./data/settings.json` — port, admin URL, upstream address, upstream ID, log_requests, **web**
- `./data/secrets.json` — admin key, admin token (gitignored)
- `./data/logins.json` — user accounts (gitignored)
- `./data/runtime/access_tokens/` — on-disk token records (gitignored)
- `./data/runtime/datastores/` — per-datastore JSON files (gitignored)
- `./VERSION` — version string read at startup (returned by `/login` endpoint)
- Environment variables: `APISIX_ADMIN_URL`, `APISIX_UPSTREAM_ID`, `APISIX_UPSTREAM_ADDR`, `APISIX_ROUTE_ID`, `APISIX_DOCS_ROUTE_ID`, `APISIX_OPENAPI_ROUTE_ID`, `APISIX_LOGIN_ROUTE_ID`, `APISIX_WHOAMI_ROUTE_ID`, `APISIX_NEWUSER_ROUTE_ID`, `APISIX_ADDKEY_ROUTE_ID`, `APISIX_DELETE_ROUTE_ID`, `APISIX_GET_ROUTE_ID`, `APISIX_GETDATASTORE_ROUTE_ID`, `APISIX_SETUP_DATASTORE_ROUTE_ID`, `APISIX_KEYS_IN_DATASTORE_ROUTE_ID`, `APISIX_GET_DATASTORE_WS_ROUTE_ID`, `APISIX_DATASTORE_LOG_REQUESTS`, **`APISIX_WEB_URL`**

The `log_requests` setting (settings.json key or `APISIX_DATASTORE_LOG_REQUESTS` env var) controls request logging. When enabled, the datastore service logs each `AddKey`, `DeleteKey`, `DeleteID`, `GetKey`, `GetDatastore`, `GetKeys`, and `SetupDatastore` call, and the HTTP handler logs every incoming request with its method, path, and remote address.

---

## 13. Running

```sh
# Install dependencies
go mod tidy

# Build
go build ./...

# Run all tests (with race detector)
go test -race ./...

# Build WebSocket test binary
go build -o testing/test_websocket testing/test_websocket.go

# Run the server
go run ./cmd/api-collection

# Run end-to-end tests against a running server
./testing/integration_test.sh
```

Environment variables for `integration_test.sh`:
- `API_BASE_URL` — server URL (default `http://localhost:8080`)
- `API_USERNAME` / `API_PASSWORD` — account credentials
- `ALLDAY_ADMIN_TOKEN` — admin token for account creation (read from `./data/secrets.json` if unset)
- `API_TOKEN` — bearer token for WebSocket tests
- `API_DATASTORE`, `API_KEY`, `API_VALUE` — datastore test parameters

---

## 14. Security Notes

- `./data/secrets.json` contains the `admin_token` — keep it private (gitignored).
- `./data/logins.json` contains bcrypt password hashes — keep it private (gitignored).
- Tokens are not stored in plaintext on disk; only their SHA-256 digest is used for lookup.
- Token lifetime is 60 minutes. Expired tokens are rejected and removed.
- Use HTTPS when sending passwords or bearer tokens over untrusted networks.
