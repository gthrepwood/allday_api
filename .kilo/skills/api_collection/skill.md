---
name: api_collection
version: 1.0.0
author: api_collection maintainers
license: GPL-3.0-only
description: How to use the api_collection Go service (auth, datastore, APISIX, HTTP API) programmatically or from any application via HTTP, including login/token handling, datastore CRUD, WebSocket, and settings.
---

# Skill: Using api_collection

This skill helps an AI agent use the `api_collection` Go service. Two modes:

1. **In-process** — import the Go packages (`internal/auth`, `internal/datastore`,
   `internal/apisix`, `internal/httpapi`) and call services directly.
2. **Out-of-process** — call the HTTP API from any language using
   `/login` → bearer token → datastore endpoints.

Base URL default: `http://localhost:8080` (or behind APISIX at `http://<host>:9080`).

## When to Use

Use this skill when you need to interact with the `api_collection` Go service:

- Programmatically in Go — import `internal/auth`, `internal/datastore`, `internal/apisix`, `internal/httpapi` and call services directly.
- From any language/application — call the HTTP API (`/login` → bearer token → datastore endpoints).
- Over WebSocket — subscribe to datastore change events via `/getdatastorews`.

---

## Quick start (HTTP, from any app)

```sh
# 1) Create an account (needs admin token from ./data/secrets.json:admin_token)
curl -X POST http://localhost:8080/newuser \
  -H 'Content-Type: application/json' \
  -d '{"token":"<admin_token>","username":"app","password":"secret"}'

# 2) Log in -> token
TOKEN=$(curl -s -X POST http://localhost:8080/login \
  -H 'Content-Type: application/json' \
  -d '{"loginname":"app","password":"secret"}' | jq -r '.AccesToken')

# 3) Store a key/value
curl -X POST http://localhost:8080/addkey \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"datastore":"app","key":"color","value":"blue"}'

# 4) Read values for a key
curl 'http://localhost:8080/get?datastore=app&key=color' \
  -H "Authorization: Bearer $TOKEN"
```

---

## Authentication

`POST /login` body: `{"loginname","password"}` → response:
`{"AccesToken":"...","Version":"..."}`.

Note the spelling `AccesToken` (missing 'e'). Tokens last **60 minutes**; re-login
while unexpired returns the same token.

Send the token on any protected request via any of:
- `Authorization: Bearer <AccesToken>` (recommended)
- `AccesToken: <AccesToken>` header
- WebSocket query: `?token=<AccesToken>`

`GET /whoami` returns the username for a valid token.

### Admin token (not a bearer token)

`POST /newuser`, `POST /datastore/access`, and `GET /db` accept the local admin
token via header (`Authorization: Bearer <admin_token>`, `AccesToken`, or JSON body
`{"token":"..."}` for `/db` and `/datastore/access`). `POST /newuser` also accepts
body `{"token","username","password"}`.

`POST /login/google` accepts `{"id_token"}` (Google ID token) → same token response.

### Accounts

Accounts live in `./data/logins.json`. `POST /login` returns `503` when no accounts
exist. `POST /newuser` creates accounts (201, 409 if exists, 401 bad admin token).

---

## Protected endpoints (bearer token)

| Method | Path | Description | Success | Errors |
|--------|------|-------------|---------|--------|
| `POST` | `/addkey` | `{"datastore","key","value"}` → `{"count"}` | 201 | 400,401,409 |
| `DELETE` | `/delete` | `{"datastore","key"|"id"}` → `{"deleted"}` | 200 | 400,401,403 |
| `PATCH` | `/update` | `{"datastore","key","value"}` → `{"updated"}` | 200 | 400,401,403 |
| `POST` | `/rename` | `{"datastore","old_key","new_key"}` → `{"updated"}` | 200 | 400,401,403,409 |
| `POST` | `/completed` | `{"datastore","key"}` → `{"updated","status","datastore","key"}` | 200 | 400,401,500 |
| `POST` | `/uncompleted` | `{"datastore","key"}` → `{"updated","status","datastore","key"}` | 200 | 400,401,500 |
| `GET` | `/get` | `?datastore=&key=` → `{"values":[...]}` | 200 | 400,401 |
| `GET` | `/getdatastore` | `?datastore=` → records+rules | 200 | 400,401 |
| `GET` | `/keysindatastore` | `?datastore=` → unique keys | 200 | 400,401 |
| `POST` | `/setupdatastore` | `{"datastore","key_unique","value_unique","key_value_unique"}` | 200 | 400,401,500 |
| `GET` | `/setupdatastore` | `?datastore=` → rules | 200 | 400,401 |
| `POST` | `/authorize` | `{"datastore","key","user","read","write"}` | 200 | 400,401 |
| `DELETE` | `/authorize` | `{"datastore","key","user"}` | 200 | 400,401 |
| `GET` | `/datastore/access` | `?datastore=&key?` → read/write lists | 200 | 400,401 |
| `GET` | `/getdatastorews` | WebSocket event stream | 101 | 401 |

### Uniqueness rules (`/setupdatastore`)

| Rule | On `/addkey` |
|------|-------------|
| `key_unique` | Reject duplicate key (409) |
| `value_unique` | Reject duplicate value (409) |
| `key_value_unique` | Reject duplicate key+value (409) |

Rules persist per datastore and apply on every `/addkey`. `/getdatastore` returns
rules alongside records.

### Completion status (`/completed`, `/uncompleted`)

Each record has a `completed` boolean field (default `false`) exposed via
`/getdatastore` and `/get`. `POST /completed` sets `completed=true` on all records
matching a key; `POST /uncompleted` sets `completed=false`. Both return `{"updated","status","datastore","key"}`.
Requires write access to the datastore.

### Access control

Each datastore has `read`/`write` user lists. First access adds the user to both.
Use `/authorize` (POST/DELETE) to grant/revoke per datastore or key. `write`
implies `read`.

`POST /datastore/access` (admin token) **replaces** the whole read/write lists for a
datastore. `GET /datastore/access` returns grants for a datastore (and optional `key`).

### Unauthenticated endpoints

- `GET /time` — RFC 3339 UTC time
- `GET /getdefaults?topic=<topic>` — embedded `common.json` for topic (no `/`, `.`, `..`; 400/404 otherwise)
- `GET /docs`, `GET /openapi.json`, `GET /robots.txt`
- `GET /refresh` — re-read settings, invalidate caches; requires a bearer token
- `POST /login`, `POST /login/google`

### Admin / debug endpoints

- `GET /db` — dump all records + grants as text (admin token)
- `GET /settings`, `POST /settings` — runtime settings (bearer)

---

## Settings

`GET /settings` returns `{port, admin_url, upstream_addr, upstream_id, log_requests, log_response, web}`.

`POST /settings` accepts optional fields and merges them (only provided fields
change). On an actual change it backs up to `settings.json.<YYYYMMDD-HHMMSS>` then
writes, applies runtime changes (log_requests/log_response) immediately, returns the
full object. Invalid port → 400; no-op → no backup, file untouched.

Overridable via env: `LISTEN_ADDR`, `APISIX_ADMIN_URL`, `APISIX_UPSTREAM_ADDR`,
`APISIX_UPSTREAM_ID`, `APISIX_DATASTORE_LOG_REQUESTS`, `APISIX_DATASTORE_LOG_RESPONSE`,
`APISIX_WEB_URL`.

`GET /refresh` requires a bearer token and forces a re-read and cache invalidation.

`GET /db` (admin token) dumps all data/grants.

---

## WebSocket `/getdatastorews`

Connect with bearer header, `AccesToken` header, or `?token=` query. Browser
connections must be same-origin. Receives JSON events on every add/update/delete:

```json
{"action":"add","datastore":"app","key":"color","value":"blue","id":"abc123","added_at":"..."}
{"action":"update","datastore":"app","key":"color","value":"green","id":"abc123","added_at":"..."}
{"action":"delete","datastore":"app","key":"color","id":"abc123"}
```

Events are pushed only when the subscriber has read access to the datastore/key.

---

## Error statuses

`400` malformed input · `401` missing/invalid/expired token · `403` access denied ·
`404` not found/default topic · `405` wrong method · `409` uniqueness conflict ·
`500` internal · `503` no accounts (on `/login`).

Unsupported methods on an existing path return `405`.

---

## In-process Go usage

```go
import (
    "api_collection/internal/auth"
    "api_collection/internal/datastore"
    "api_collection/internal/httpapi"
)

// Auth
authSvc, _ := auth.NewService("./data/logins.json", "./data/access_tokens")
token, _ := authSvc.Login("app", "secret")
name, _ := authSvc.WhoAmI(token) // "app"

// Datastore (JSON mode)
dsSvc, _ := datastore.NewService("./data/datastores")
dsSvc.SetupDatastore("app", "app", datastore.Rules{KeyUnique: true})
count, _ := dsSvc.AddKey("app", "app", "color", "blue") // 1
recs, _ := dsSvc.GetDatastore("app", "app")

// HTTP handler (wire into your own server)
handler := httpapi.NewHandler(authSvc, "admin-token", dsSvc, "./data/settings.json", "", "1.0.12")
```

`httpapi.NewHandler(authenticator, adminToken, datastore, settingsFile, webURL, version)`
returns an `http.Handler`. Wire services together in `cmd/api-collection/main.go`.

---

## Running / testing

```sh
go build ./...
go run ./cmd/api-collection
go test ./...
go test -race ./...
go test -run '^$' -bench . -benchmem ./...
```

Integration against a live server:
`go test -race -v ./internal/httpapi -run TestIntegrationWorkflow -test.baseurl=<url> -test.admintoken=<token>`.

---

## Security / gotchas for the AI agent

- Treat `./data/secrets.json` (admin_token, adminkey) and `./data/logins.json` as secrets; they are gitignored.
- Token is returned only via `/login`; it is not stored in plaintext (SHA-256 digest only).
- `/db` exposes all data — protect the admin token.
- `/robots.txt` disallows crawlers from sensitive paths.
- `0` results in `DELETE` mean no matching records; not necessarily an error.
- When `id` is present on `DELETE /delete`, it takes precedence over `key`.
- `/rename` returns 409 if new key exists (when key_unique on) and 403 on write denial.
