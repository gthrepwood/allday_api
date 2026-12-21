# Go Time Server

A Go HTTP service that exposes key/value datastore operations and auth, fronted by
Apache APISIX. It registers an upstream and routes in APISIX at startup, then serves
the API on a configurable port.

This document is the single reference for setup, usage, endpoints, testing, and
security. Settings API details are merged in here (see [Settings API](#settings-api)).

---

## Contents

1. [Quick start](#quick-start)
2. [Setup: config and secrets](#setup-config-and-secrets)
3. [Running: local, container, Unraid, VS Code](#running-local-container-unraid-vs-code)
4. [Endpoints](#endpoints)
5. [Authentication](#authentication)
6. [Datastore](#datastore)
7. [Settings API](#settings-api)
8. [Defaults endpoint](#defaults-endpoint)
9. [WebSocket change stream](#websocket-change-stream)
10. [Error responses](#error-responses)
11. [Testing](#testing)
12. [Project layout](#project-layout)
13. [Security notes](#security-notes)

---

## Quick start

Minimal flow to get a working account and store/read a value:

```sh
# 1. Start the server (see Running section)
go run ./cmd/api-collection

# 2. Create the first account using the admin token from ./data/secrets.json
curl -X POST http://127.0.0.1:8080/newuser \
  -H 'Content-Type: application/json' \
  -d '{"token":"<admin_token>","username":"alice","password":"<password>"}'

# 3. Log in to get an access token
curl -X POST http://127.0.0.1:8080/login \
  -H 'Content-Type: application/json' \
  -d '{"loginname":"alice","password":"<password>"}'
# -> {"AccesToken":"...","Version":"..."}

# 4. Store a key/value pair
curl -X POST http://127.0.0.1:8080/addkey \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <AccesToken>' \
  -d '{"datastore":"app","key":"color","value":"blue"}'

# 5. Read it back
curl 'http://127.0.0.1:8080/get?datastore=app&key=color' \
  -H 'Authorization: Bearer <AccesToken>'
# -> {"values":["blue"]}
```

---

## Setup: config and secrets

### Prerequisites

- Go 1.22 or newer
- A running APISIX instance with the Admin API enabled
- An APISIX Admin API key

The application reads configuration from `./data/settings.json` and stores accounts
and tokens under `./data`. Leave `upstream_addr` blank to auto-select the local
address used to reach the APISIX Admin API:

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

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `port` | int | 8080 | HTTP listen port (1-65535) |
| `admin_url` | string | — | APISIX Admin API URL |
| `upstream_addr` | string | `""` | Upstream address for APISIX (`""` = auto-detect) |
| `upstream_id` | string | `go-time-upstream` | Upstream ID in APISIX |
| `log_requests` | bool | `true` | Enable request logging |
| `log_response` | bool | `false` | Enable datastore response logging; HTTP response bodies are never logged |
| `web` | string | — | Web interface URL for viewing todo data |

### Secrets

Set the APISIX admin key in `./data/secrets.json`:

```json
{
  "adminkey": "<APISIX admin key>",
  "admin_token": "<generated local user-creation token>"
}
```

Alternatively provide the key via `APISIX_API_KEY` env var:

```sh
export APISIX_API_KEY='<APISIX admin key>'
go run ./cmd/api-collection
```

If both `APISIX_API_KEY` and `adminkey` in `secrets.json` are set, the environment
variable takes precedence and its value is saved to `secrets.json`.

Both secrets can be supplied by Compose. Add them to an `.env` beside `compose.yaml`:

```dotenv
APISIX_API_KEY=<APISIX admin key>
ALLDAY_ADMIN_TOKEN=<local user-creation token>
```

Keep `.env` private. If `ALLDAY_ADMIN_TOKEN` is omitted, the app generates and
persists `admin_token` in `./data/secrets.json` on first startup; that value is used
to create the first account. Keep this file private.

If no APISIX key is configured, startup creates the secrets file and then exits with
an error; add the key to the file or environment and start again.

On first startup the app creates `./data/secrets.json`, `./data/logins.json`,
`./data/access_tokens/`, and `./data/datastores/`.

---

## Running: local, container, Unraid, VS Code

### Local (Go)

```sh
go mod tidy
go build ./...
go run ./cmd/api-collection
```

### Docker / Podman

Build and run:

```sh
docker build -t api-collection:latest .
docker run --rm -p 127.0.0.1:8080:8080 \
  -v ./data:/data \
  -e APISIX_API_KEY='<APISIX admin key>' \
  api-collection:latest
```

Or with Buildah/Podman:

```sh
buildah bud -t api-collection:latest .
podman build -t api-collection:latest .
podman run --rm -p 127.0.0.1:8080:8080 -v ./data:/data -e APISIX_API_KEY='<APISIX admin key>' api-collection:latest
```

To use a different port, change `port` in `./data/settings.json` and publish the
same port, e.g. `-p 9090:9090`.

Push a versioned image to Docker Hub (see `VERSION` and `docker-push.sh`):

```sh
docker login
./docker-push.sh
```

The script pushes `gthrepwood/api_collection:v<next>` and updates `VERSION`.

The container stores secrets and account data in `/data`; mounting `./data` preserves
them across restarts. `LISTEN_ADDR`, `APISIX_ADMIN_URL`, `APISIX_UPSTREAM_ADDR`,
`APISIX_UPSTREAM_ID`, and `APISIX_WEB_URL` environment variables override their
corresponding settings.

### Docker Compose on Unraid

The repository includes `compose.yaml` for Unraid. Before starting it, create the
persistent appdata directory:

```sh
mkdir -p /mnt/user/appdata/api-collection
```

The Compose file publishes host port `8080` by default and configures the APISIX
Admin API URL and upstream ID. Unless you set `APISIX_UPSTREAM_ADDR`, the app selects
the local address used to reach the Admin API and logs the address it registers. In
container deployments, verify that APISIX can reach the detected container address;
otherwise set `APISIX_UPSTREAM_ADDR` to a reachable address:

```dotenv
PORT=8080
APISIX_ADMIN_URL=http://192.168.100.227:9180/apisix/admin
APISIX_UPSTREAM_ID=go-time-upstream
APISIX_API_KEY=<APISIX admin key>
ALLDAY_ADMIN_TOKEN=<local user-creation token>
```

`PORT` sets the published host port; the app listens on `8080` inside the container.
The API key and optional admin token can instead be stored in
`/mnt/user/appdata/api-collection/secrets.json`. Keep credentials private.

For a complete example that also runs etcd, APISIX, and the APISIX Dashboard, see
[`api-stack.yaml`](./api-stack.yaml). It expects APISIX/Dashboard config files at
`/mnt/user/appdata/apisix/`; configure the Admin API key in the APISIX config and
provide the same value as `APISIX_API_KEY` to the app. The app connects to APISIX and
its upstream by Compose service names. The example publishes the Admin API on port
`9180`, so restrict access to trusted hosts.

From the repository directory:

```sh
docker compose -f compose.yaml pull
docker compose -f compose.yaml up -d
```

Unraid's Compose Manager can also select `compose.yaml` and run **Compose Up**. The
service persists data in `/mnt/user/appdata/api-collection` and listens on port `8080`
inside the container (at host port `PORT`, or `8080` if unset).

### VS Code

Select **Launch Go Time Server** in Run and Debug and press F5.

The workspace styles directory names blue in VS Code's tree using
`.vscode/custom.css`. To enable, install the
[Custom CSS and JS Loader](https://marketplace.visualstudio.com/items?itemName=be5invis.vscode-custom-css)
extension (`be5invis.vscode-custom-css`), run **Enable Custom CSS and JS** from the
Command Palette, and restart VS Code. The workspace settings already point the
extension to the stylesheet. The extension modifies VS Code installation files and
is unsupported; use at your own risk.

---

## Endpoints

Supported methods return `405 Method Not Allowed` otherwise. `/db` and `/robots.txt`
are admin/debug helpers described under [Settings API](#settings-api).

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| `GET` | `/time` | No | Current UTC time (RFC 3339) |
| `POST` | `/login` | No | Returns `AccesToken` and `Version` |
| `POST` | `/login/google` | No | Exchange a Google `id_token` for an access token |
| `POST` | `/newuser` | Admin token (body `token`) | Create an account |
| `GET` | `/whoami` | Bearer | Return logged-in username |
| `GET` | `/users` | Bearer | List all registered usernames |
| `GET` | `/getdefaults?topic=<topic>` | No | Return embedded defaults for `topic` |
| `GET` | `/docs` | No | Interactive Swagger UI |
| `GET` | `/openapi.json` | No | OpenAPI 3.0 specification |
| `GET` | `/robots.txt` | No | robots.txt disallowing sensitive paths |
| `POST` | `/addkey` | Bearer | Store `datastore`/`key`/`value`; returns `count` |
| `DELETE` | `/delete` | Bearer | Remove records by `key` or `id`; returns `deleted` |
| `PATCH` | `/update` | Bearer | Update `datastore`/`key`/`value`; returns `updated` |
| `POST` | `/rename` | Bearer | Rename `old_key` to `new_key`; returns `updated` |
| `GET` | `/get` | Bearer | Return `values` for `datastore`/`key` |
| `GET` | `/getdatastore` | Bearer | Return all records + rules for `datastore` |
| `GET` | `/keysindatastore` | Bearer | Return unique keys for `datastore` |
| `POST` | `/setupdatastore` | Bearer | Configure uniqueness rules |
| `GET` | `/setupdatastore` | Bearer | Return configured uniqueness rules |
| `POST` | `/authorize` | Bearer | Grant a user read/write to a datastore or key |
| `DELETE` | `/authorize` | Bearer | Revoke a user's access to a datastore or key |
| `GET` | `/getdatastorews` | Bearer | WebSocket stream of datastore change events |
| `GET` | `/refresh` | Bearer | Force re-read settings and invalidate caches |
| `GET` | `/settings` | Bearer | Get current settings |
| `POST` | `/settings` | Bearer | Update settings |
| `POST` | `/datastore/access` | Admin token (body `token`) | Update datastore read/write access lists |
| `GET` | `/datastore/access` | Bearer | Get read/write access grants for a datastore/key |
| `GET` | `/db` | Admin token (header or body) | Dump all records and authorizations (text) |

Datastore endpoints (`/addkey`, `/delete`, `/update`, `/rename`, `/get`,
`getdatastore`, `keysindatastore`, `setupdatastore`, `authorize`, `getdatastorews`,
`datastore/access`) require a bearer token. `/login`, `/newuser` (admin token in
body), `/datastore/access` (admin token in body), and `/db` (admin token in header
or body) do not use the bearer path. The OpenAPI spec at `/openapi.json` documents
each operation with its security scheme.

---

## Authentication

### Login and tokens

```sh
curl -X POST http://127.0.0.1:8080/login \
  -H 'Content-Type: application/json' \
  -d '{"loginname":"alice","password":"<password>"}'
```

Response:

```json
{
  "AccesToken": "SLwW22kM9j_W4q98FObz_K35mSMvs2sEqr-0EQyH0Yw",
  "Version": "1.0.12"
}
```

The field is spelled `AccesToken` (note the spelling). Tokens last 60 minutes.
Calling `/login` again with valid credentials while the token is unexpired returns
the **same** token; a new one is generated only when the previous expires. Tokens
are not stored in plaintext — their SHA-256 digest locates the on-disk record.

Google login exchanges a Google ID token:

```sh
curl -X POST http://127.0.0.1:8080/login/google \
  -H 'Content-Type: application/json' \
  -d '{"id_token":"<google-id-token>"}'
```

Requires a configured Google client ID. Returns `401` on invalid token.

### Sending the token

- `Authorization: Bearer <AccesToken>` (recommended)
- `AccesToken: <AccesToken>` header
- WebSocket query parameter for `/getdatastorews`: `?token=<AccesToken>`

### Admin token

Some endpoints (`/newuser`, `POST /datastore/access`, `/db`) use the local admin
token instead of a bearer token:

- `/newuser` — body `{"token":"<admin_token>", ...}`
- `POST /datastore/access` — body `{"token":"<admin_token>", ...}`
- `/db` — `Authorization: Bearer <admin_token>` header, `AccesToken` header, or
  body `{"token":"<admin_token>"}`

The admin token is in `./data/secrets.json` (field `admin_token`) or
`ALLDAY_ADMIN_TOKEN`.

### Accounts

Accounts are stored in `./data/logins.json` as a `users` mapping of usernames to
bcrypt hashes. `POST /newuser` creates accounts without a restart; until an account
exists, `POST /login` returns `503 Service Unavailable`.

---

## Datastore

`/addkey`, `/delete`, `/update`, `/rename`, `/get`, `/getdatastore`,
`/keysindatastore`, `/setupdatastore`, `/authorize`, `/getdatastorews` require a
bearer token. Keys are not unique within a datastore unless a rule is configured;
each record stores its UTC `added_at` timestamp.

### Store / update / rename

```sh
# Add a key/value (returns count of records for that key)
curl -X POST http://127.0.0.1:8080/addkey \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <AccesToken>' \
  -d '{"datastore":"app","key":"color","value":"blue"}'

# Update a key's value
curl -X PATCH http://127.0.0.1:8080/update \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <AccesToken>' \
  -d '{"datastore":"app","key":"color","value":"green"}'

# Rename a key
curl -X POST http://127.0.0.1:8080/rename \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <AccesToken>' \
  -d '{"datastore":"app","old_key":"color","new_key":"colour"}'
```

`/update` returns `403` on write access denied, `409` if `key_unique` is on and the
new key exists (rename). `/rename` returns `403` on write access denied and `409`
if the new key already exists.

### Delete

```sh
# Delete all records for a key
curl -X DELETE http://127.0.0.1:8080/delete \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <AccesToken>' \
  -d '{"datastore":"app","key":"color"}'

# Delete a single record by id (takes precedence over key)
curl -X DELETE http://127.0.0.1:8080/delete \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <AccesToken>' \
  -d '{"datastore":"app","id":"<record-id>"}'
```

### Read

```sh
# All values for a key
curl 'http://127.0.0.1:8080/get?datastore=app&key=color' \
  -H 'Authorization: Bearer <AccesToken>'

# Every record in a datastore (with rules)
curl 'http://127.0.0.1:8080/getdatastore?datastore=app' \
  -H 'Authorization: Bearer <AccesToken>'

# All unique keys in a datastore
curl 'http://127.0.0.1:8080/keysindatastore?datastore=app' \
  -H 'Authorization: Bearer <AccesToken>'
```

### Uniqueness rules

Configure rules on a datastore (enforced on `/addkey`, returns `409` on violation):

```sh
curl -X POST http://127.0.0.1:8080/setupdatastore \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <AccesToken>' \
  -d '{"datastore":"app","key_unique":true,"value_unique":false,"key_value_unique":true}'
```

Rules are persisted per datastore and applied on every subsequent `/addkey`.

| Rule | Behavior |
|------|---------|
| `key_unique` | Reject adding a record whose key exists in the datastore |
| `value_unique` | Reject adding a record whose value exists in the datastore |
| `key_value_unique` | Reject a record whose key+value combination exists |

Rules apply on `/addkey`; `/getdatastore` returns the rules alongside records.

### Access control and sharing

Every datastore has `read` and `write` user lists. On first access, the user is
added to both lists. Grant/revoke per datastore or key:

```sh
# Grant user2 read/write access to key "color" in "app"
curl -X POST http://127.0.0.1:8080/authorize \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <owner-token>' \
  -d '{"datastore":"app","key":"color","user":"user2","read":true,"write":false}'

# Revoke that grant
curl -X DELETE http://127.0.0.1:8080/authorize \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <owner-token>' \
  -d '{"datastore":"app","key":"color","user":"user2"}'

# Get grants for a datastore/key (optionally with ?key=)
curl 'http://127.0.0.1:8080/datastore/access?datastore=app&key=color' \
  -H 'Authorization: Bearer <access-token>'
```

Response for `/datastore/access`:

```json
{"datastore":"app","key":"color","read":["user2"],"write":["owner"]}
```

`POST /datastore/access` (admin token in body) replaces the entire read/write lists:

```sh
curl -X POST http://127.0.0.1:8080/datastore/access \
  -H 'Content-Type: application/json' \
  -d '{"token":"<admin_token>","datastore":"app","read":["alice","bob"],"write":["alice"]}'
```

### Websocket change stream

See [WebSocket change stream](#websocket-change-stream).

---

## Settings API

### GET /settings

Returns the current runtime settings from `./data/settings.json`.

```sh
curl -s http://127.0.0.1:8080/settings \
  -H 'Authorization: Bearer <access-token>'
```

Response:

```json
{
  "admin_url": "http://192.168.100.227:9180/apisix/admin",
  "log_requests": true,
  "log_response": false,
  "port": 8080,
  "upstream_addr": "",
  "upstream_id": "go-time-upstream",
  "web": "http://localhost:8082/"
}
```

### POST /settings

Updates `./data/settings.json`. Accepts a JSON object with optional fields; only
provided fields are changed.

```sh
curl -s -X POST http://127.0.0.1:8080/settings \
  -H 'Authorization: Bearer <access-token>' \
  -H 'Content-Type: application/json' \
  -d '{"web":"http://localhost:3000/"}'
```

| Field | Type | Description |
|-------|------|-------------|
| `port` | int | HTTP listen port (1-65535) |
| `admin_url` | string | APISIX Admin API URL |
| `upstream_addr` | string | Upstream address (`""` = auto-detect) |
| `upstream_id` | string | Upstream ID in APISIX |
| `log_requests` | bool | Enable request logging |
| `log_response` | bool | Enable datastore response logging; HTTP response bodies are never logged |
| `web` | string | Web interface URL for todo data |

Behavior:

- Creates a timestamped backup (`settings.json.YYYYMMDD-HHMMSS`) before changes
- Applies runtime changes immediately (e.g. `log_requests`, `log_response`)
- HTTP request and response bodies are never written to logs, even when request logging is enabled
- Returns the full updated settings object
- Returns `400 Bad Request` for invalid values (e.g. port out of range)
- If no field actually changes, no backup is created and the file is untouched

### Environment variable overrides

| Setting | Env var |
|---------|---------|
| `port` | `LISTEN_ADDR` |
| `admin_url` | `APISIX_ADMIN_URL` |
| `upstream_addr` | `APISIX_UPSTREAM_ADDR` |
| `upstream_id` | `APISIX_UPSTREAM_ID` |
| `log_requests` | `APISIX_DATASTORE_LOG_REQUESTS` |
| `log_response` | `APISIX_DATASTORE_LOG_RESPONSE` |
| `web` | `APISIX_WEB_URL` |

### /refresh

Force an immediate re-read of `settings.json` from disk and invalidate both the
settings cache and the datastore read cache. Use after externally modifying
`settings.json` to pick up changes without restarting. Requires a bearer token.

```sh
curl 'http://127.0.0.1:8080/refresh' \
  -H 'Authorization: Bearer <access-token>'
# -> {"status":"refreshed"}
```

### /db (admin dump)

Dumps all records and access grants as plain text. Requires the admin token via
`Authorization: Bearer`, `AccesToken` header, or body `{"token":"<admin_token>"}`.
Returns `401` for missing/invalid token, `400` for malformed JSON body.

```sh
curl 'http://127.0.0.1:8080/db' -H 'Authorization: Bearer <admin_token>'
```

---

## Defaults endpoint

`GET /getdefaults?topic=<topic>` returns the embedded defaults file
`data/default/<topic>/common.json` (e.g. `topic=todo` returns
`data/default/todo/common.json`). The `topic` must be a single path segment (no
`/`, not `.` or `..`); otherwise `400 Bad Request`. A missing file returns `404 Not
Found`. No authentication is required.

```sh
curl 'http://127.0.0.1:8080/getdefaults?topic=todo'
```

Response: the raw contents of `common.json` served as `application/json`.

---

## WebSocket change stream

`GET /getdatastorews` pushes JSON events for every add/update/delete on any
datastore. Authenticate via `Authorization: Bearer`, `AccesToken` header, or
`token` query parameter. Browser WebSocket connections must be same-origin.

Event format:

```json
{"action":"add","datastore":"app","key":"color","value":"blue","id":"abc123","added_at":"2026-11-27T13:54:00Z"}
{"action":"update","datastore":"app","key":"color","value":"green","id":"abc123","added_at":"2026-11-27T13:55:00Z"}
{"action":"delete","datastore":"app","key":"color","id":"abc123"}
```

Python example:

```python
import websocket, json

ws = websocket.create_connection("ws://127.0.0.1:8080/getdatastorews?token=<AccesToken>")
print(json.loads(ws.recv()))
ws.close()
```

Or connect with a bearer header.

---

## Error responses

| Status | Meaning |
|--------|---------|
| `400` | Malformed request (missing/invalid body or query params) |
| `401` | Missing, invalid, or expired bearer/admin token |
| `403` | Write/read access denied (datastore) |
| `405` | Method not allowed for that path |
| `409` | Uniqueness rule violated on `/addkey` (and `/rename` conflict) |
| `404` | Resource or default topic not found |
| `500` | Internal server error |
| `503` | No login accounts configured yet (on `/login`) |

---

## Testing

```sh
# Full suite (with race detector)
go test -race ./...

# Just httpapi unit tests
go test ./internal/httpapi/ -v

# Benchmarks
go test -run '^$' -bench . -benchmem ./...
go test -run '^$' -bench BenchmarkAddKey -benchmem ./internal/datastore
go test -run '^$' -bench BenchmarkHTTP -benchtime=5s ./internal/httpapi
```

Integration test against a running server (specific server):

```sh
go test -race -v ./internal/httpapi -run TestIntegrationWorkflow \
  -test.baseurl=http://192.168.100.135:8080 \
  -test.admintoken=<admin_token>
```

The integration test creates a test user, logs in, runs the workflow, and tests
WebSocket connectivity. Script env vars: `API_BASE_URL`, `API_USERNAME`,
`API_PASSWORD`, `ALLDAY_ADMIN_TOKEN`, `API_TOKEN`, `API_DATASTORE`, `API_KEY`,
`API_VALUE`.

Build the WebSocket test helper:

```sh
go build -o testing/test_websocket testing/test_websocket.go
```

---

## Project layout

- `cmd/api-collection/`: application startup and configuration
- `internal/apisix/`: APISIX route synchronization and upstream validation
- `internal/auth/`: bcrypt login verification and persistent access tokens
- `internal/datastore/`: key/value datastore (JSON and SQLite), audit logging
- `internal/httpapi/`: HTTP handlers, OpenAPI specification, and Swagger UI

At startup, the server creates the shared APISIX upstream `go-time-upstream` for the
detected local address (or `APISIX_UPSTREAM_ADDR`), then registers `/login`,
`/newuser`, `/time`, `/mysetup`, `/whoami`, `/addkey`, `/delete`, `/update`, `/get`,
`/getdefaults`, `/docs`, and `/openapi.json` using that upstream ID. The defaults use
APISIX at `192.168.100.227:9180` with route IDs `time` for `/time` and
`go-time-docs`, `go-time-openapi`, `go-time-login`, `go-time-whoami`,
`go-time-newuser`, `go-time-addkey`, `go-time-delete`, `go-time-update`, and
`go-time-get` for the other paths. Override these with `APISIX_ADMIN_URL`,
`APISIX_UPSTREAM_ID`, `APISIX_UPSTREAM_ADDR`, `APISIX_ROUTE_ID`,
`APISIX_DOCS_ROUTE_ID`, `APISIX_OPENAPI_ROUTE_ID`, `APISIX_LOGIN_ROUTE_ID`,
`APISIX_WHOAMI_ROUTE_ID`, `APISIX_NEWUSER_ROUTE_ID`, `APISIX_ADDKEY_ROUTE_ID`,
`APISIX_DELETE_ROUTE_ID`, `APISIX_GET_ROUTE_ID`, and
`APISIX_GETDEFAULTS_ROUTE_ID` as needed.

### Data files

On startup the server creates `./data/logins.json` and `./data/access_tokens` if
missing. Accounts are stored in JSON as a `users` mapping of usernames to bcrypt
hashes. `POST /newuser` creates accounts without a restart; until an account is
added, `POST /login` returns `503 Service Unavailable`. Tokens are persisted under
`./data/access_tokens` with a 60-minute expiry; the token value is not stored, its
SHA-256 digest locates the record.

Key/value records are stored under `./data/datastores/` (JSON mode, one file per
datastore) or in the SQLite database (`records`, `datastores`, `users`,
`datastore_rules`, `record_access`, `audit_log`) when configured. Each record keeps
its key, value, and UTC `added_at` timestamp. Audit entries are written to
`audit_log` on datastore mutations.

---

## Security notes

- `./data/secrets.json` contains the `admin_token` — keep it private (gitignored).
- `./data/logins.json` contains bcrypt password hashes — keep it private (gitignored).
- Tokens are not stored in plaintext on disk; only their SHA-256 digest is used for
  lookup. Expired tokens are removed on startup and on use.
- Token lifetime is 60 minutes.
- The APISIX Admin API key is used only for startup route synchronization. Use HTTPS
  when sending passwords or bearer tokens over an untrusted network.
- Keep the Go service port bound to loopback or a private network. Put APISIX or another
  reverse proxy in front of it for public HTTPS access; do not publish the plain HTTP port.
- The HTTP handler sets `X-Content-Type-Options`, `X-Frame-Options`, and
  `Referrer-Policy` headers. Configure TLS certificates, HTTP-to-HTTPS redirects, and
  HSTS at APISIX or the external reverse proxy.
- Request and response bodies are not logged by the HTTP handler. Query-string tokens
  are redacted from HTTP access logs, but bearer tokens should still be sent in headers
  whenever possible.
- Runtime SQLite databases under `data/runtime/` and `data/tmp/datastore.db` are ignored
  by Git and must not be committed.
- `/db` dumps all data and grants — protect the admin token like a password.
- `/robots.txt` disallows crawlers from sensitive paths.
