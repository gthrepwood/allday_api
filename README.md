# Go Time Server

## Setup

### Prerequisites

- Go 1.22 or newer
- A running APISIX instance with the Admin API enabled
- An APISIX Admin API key

The application reads its configuration from `./data/settings.json` and stores
local accounts and secrets under `./data`. Edit `./data/settings.json` for the
listen port, APISIX endpoints, and the web interface URL. Leave `upstream_addr` blank to automatically
select the local address used to reach the APISIX Admin API:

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

- `port`: HTTP listen port (default 8080)
- `admin_url`: APISIX Admin API URL
- `upstream_addr`: Upstream address for APISIX (empty = auto-detect)
- `upstream_id`: Upstream ID in APISIX (default "go-time-upstream")
- `log_requests`: Enable request logging (default true)
- `log_response`: Enable response body logging (default false)
- `web`: Web interface URL for viewing todo data in a browser (e.g., "http://localhost:8082/")

Set the APISIX key in `./data/secrets.json`:

```json
{
  "adminkey": "<APISIX admin key>",
  "admin_token": "<generated local user-creation token>"
}
```

Alternatively, provide the key through the `APISIX_API_KEY` environment variable:

```sh
export APISIX_API_KEY='<APISIX admin key>'
go run ./cmd/api-collection
```

If both `APISIX_API_KEY` and `adminkey` in `secrets.json` are set, the
environment variable takes precedence and its value is saved to `secrets.json`.

Both secrets can be supplied by Compose. Add them to an `.env` file beside
`compose.yaml`:

```dotenv
APISIX_API_KEY=<APISIX admin key>
ALLDAY_ADMIN_TOKEN=<local user-creation token>
```

Keep `.env` private. If `ALLDAY_ADMIN_TOKEN` is omitted, the app
generates and persists `admin_token` in `./data/secrets.json` on first startup.

On first startup, the app creates `./data/secrets.json`,
`./data/logins.json`, `./data/access_tokens/`, and `./data/datastores/`. The generated
`admin_token` in `./data/secrets.json` (unless supplied through
`ALLDAY_ADMIN_TOKEN`) is used to create the first account. Keep this
file private. If no APISIX key is configured, startup creates the secrets file
and then exits with an error; add the key to the file or environment and start
the app again.

For example, with the server running locally:

```sh
curl -X POST http://127.0.0.1:8080/newuser \
  -H 'Content-Type: application/json' \
  -d '{"token":"<admin_token>","username":"alice","password":"<password>"}'

curl -X POST http://127.0.0.1:8080/login \
  -H 'Content-Type: application/json' \
  -d '{"loginname":"alice","password":"<password>"}'
```

For Unraid, see **Docker Compose on Unraid** below. Other container options
are described in **Build and run the container**.

## Docker Compose on Unraid

The repository includes `compose.yaml` for Unraid's Docker Compose setup.
Before starting it, create the persistent appdata directory:

```sh
mkdir -p /mnt/user/appdata/api-collection
```

The Compose file publishes host port `8080` by default and configures the APISIX
Admin API URL and upstream ID. Unless you set `APISIX_UPSTREAM_ADDR`, the app
selects the local address used to reach the Admin API and logs the address it
registers. In container deployments, verify that APISIX can reach the detected
container address; otherwise set `APISIX_UPSTREAM_ADDR` to a reachable address
in an `.env` file beside the Compose file:

```dotenv
PORT=8080
APISIX_ADMIN_URL=http://192.168.100.227:9180/apisix/admin
APISIX_UPSTREAM_ID=go-time-upstream
APISIX_API_KEY=<APISIX admin key>
ALLDAY_ADMIN_TOKEN=<local user-creation token>
```

`PORT` sets the published host port; the app listens on port `8080` inside the
container. The API key and optional local admin token can instead be stored in
`/mnt/user/appdata/api-collection/secrets.json`. Keep credentials private.

For a complete example that also runs etcd, APISIX, and the APISIX Dashboard,
see [`api-stack.yaml`](./api-stack.yaml). It expects the APISIX and Dashboard
configuration files at `/mnt/user/appdata/apisix/apisix-config.yaml` and
`/mnt/user/appdata/apisix/dashboard-conf.yaml`; configure the Admin API key in
the APISIX config and provide the same value as `APISIX_API_KEY` to the app.
The app connects to APISIX and its own upstream by their Compose service names.
The example publishes the Admin API on port `9180`, so restrict access to
trusted hosts.

From the repository directory, pull the published image and start the service:

```sh
docker compose -f compose.yaml pull
docker compose -f compose.yaml up -d
```

Unraid's Compose Manager can also select `compose.yaml` and run
**Compose Up** to pull and start the published image. The service persists data in
`/mnt/user/appdata/api-collection` and listens on port `8080` inside the
container (at host port `PORT`, or `8080` if unset).

Install Podman and Buildah on Ubuntu or Debian:

```sh
sudo apt update
sudo apt install podman buildah
```

## Build and run the container

The repository includes an OCI-compatible `Containerfile`. Build it with
Buildah:

```sh
buildah bud -t api-collection:latest .
```

Or build and run it with Podman:

```sh
podman build -t api-collection:latest .
podman run --rm -p 8080:8080 \
  -v ./data:/data \
  -e APISIX_API_KEY='<APISIX admin key>' \
  api-collection:latest
```

Docker-compatible engines can use the same file:

```sh
docker build -t api-collection:latest .
docker run --rm -p 8080:8080 \
  -v ./data:/data \
  -e APISIX_API_KEY='<APISIX admin key>' \
  api-collection:latest
```

To build and push a versioned image to
[Docker Hub](https://hub.docker.com/repositories/gthrepwood/api_collection),
log in first and run the repository script:

```sh
docker login
./docker-push.sh
```

Compose uses the published `v1.0.1` tag. Update the image tag in
`compose.yaml` when deploying a newly published version. The script increments
the patch version in `VERSION` after a successful push and also publishes the
`latest` tag.
For example, with `VERSION` set to `1.0.1`, running
`./docker-push.sh` pushes
`docker.io/gthrepwood/api_collection:v1.0.2` and updates `VERSION` to
`1.0.2`.

The container stores its secrets and account data in `/data`; mounting
`./data` preserves them between restarts. It reads `settings.json` from that
directory, using the defaults shown in the Setup section if the file is absent.

These values configure the listen port, APISIX Admin API URL, APISIX upstream
address, upstream ID, and the web interface URL. The `LISTEN_ADDR`, `APISIX_ADMIN_URL`,
`APISIX_UPSTREAM_ADDR`, `APISIX_UPSTREAM_ID`, and `APISIX_WEB_URL` environment variables override
their corresponding settings.

To use a different container port, change `port` in `./data/settings.json` and
publish that same port:

```sh
podman run --rm -p 9090:9090 \
  -v ./data:/data \
  -e APISIX_API_KEY='<APISIX admin key>' \
  api-collection:latest
```

In VS Code, select **Launch Go Time Server** in Run and Debug and press F5.

## VS Code tree appearance

The workspace styles directory names blue in VS Code's tree views using
`.vscode/custom.css`. To enable the styling, install the
[Custom CSS and JS Loader](https://marketplace.visualstudio.com/items?itemName=be5invis.vscode-custom-css)
extension (`be5invis.vscode-custom-css`), run **Enable Custom CSS and JS** from
the Command Palette, and restart VS Code. The workspace settings already point
the extension to the stylesheet.

The extension modifies VS Code installation files and is unsupported by VS
Code. Use it at your own risk; after VS Code updates, you may need to enable
the custom CSS again.

## Testing

Run the complete test suite:

```sh
go test ./...
```

Run the complete test suite with the race detector:

```sh
go test -race ./...
```

Run just the integration test for a specific server:

```sh
go test -race -v ./internal/httpapi -run TestIntegrationWorkflow \
  -test.baseurl=http://192.168.100.135:8080 \
  -test.admintoken=<admin_token>
```

The integration test creates a test user, logs in, runs the workflow, and tests WebSocket connectivity.

### Performance tests

Benchmarks live alongside the unit tests in `internal/datastore`, `internal/auth`, and
`internal/httpapi`. Run them with the standard benchmark flags:

```sh
# All benchmarks with allocation statistics
go test -run '^$' -bench . -benchmem ./...

# A single package or benchmark
go test -run '^$' -bench BenchmarkAddKey -benchmem ./internal/datastore
go test -run '^$' -bench BenchmarkHTTP -benchtime=5s ./internal/httpapi
```

Use `-benchtime=<duration|Nx>` to control how long each benchmark runs and
`-cpuprofile`/`-memprofile` to capture profiles for `go tool pprof`.

## Project layout

- `cmd/api-collection/`: application startup and configuration
- `internal/apisix/`: APISIX route synchronization and upstream validation
- `internal/auth/`: bcrypt login verification and persistent access tokens
- `internal/httpapi/`: HTTP handlers, OpenAPI specification, and Swagger UI

On startup, it creates the shared APISIX upstream `go-time-upstream` for the
detected local address (or `APISIX_UPSTREAM_ADDR` if configured), then registers
`/login`, `/newuser`, `/time`, `/mysetup`, `/whoami`, `/addkey`, `/delete`, `/update`, `/get`,
`/getdefaults`, `/docs`, and `/openapi.json` using that upstream ID. It serves them on port
8080. The defaults use APISIX at `192.168.100.227:9180`, with route ID `time` for `/time` and
`go-time-docs`, `go-time-openapi`, `go-time-login`, `go-time-whoami`,
`go-time-newuser`, `go-time-addkey`, `go-time-delete`, `go-time-update`, and `go-time-get` for
the other paths. Override these with `APISIX_ADMIN_URL`,
`APISIX_UPSTREAM_ID`, `APISIX_UPSTREAM_ADDR`, `APISIX_ROUTE_ID`,
`APISIX_DOCS_ROUTE_ID`, `APISIX_OPENAPI_ROUTE_ID`,
`APISIX_LOGIN_ROUTE_ID`, `APISIX_WHOAMI_ROUTE_ID`, `APISIX_NEWUSER_ROUTE_ID`,
`APISIX_ADDKEY_ROUTE_ID`, `APISIX_DELETE_ROUTE_ID`, `APISIX_GET_ROUTE_ID`,
and `APISIX_GETDEFAULTS_ROUTE_ID`,
as needed to change the defaults.

At startup the server creates `./data/logins.json` and `./data/access_tokens`
if they are missing. Accounts are stored in JSON as a `users` mapping of
usernames to bcrypt hashes. `POST /newuser` creates accounts without a restart;
until an account is added, `POST /login` returns `503 Service Unavailable`.
Tokens are persisted under `./data/access_tokens` with a 60-minute expiry. The
token value itself is not stored; its SHA-256 digest locates the on-disk record.

Key/value records are stored under `./data/datastores/`, one JSON file per
datastore. Each record keeps its key, value, and the UTC `added_at` timestamp.

## Endpoint

| Method | Path | Response |
| --- | --- | --- |
| `POST` | `/login` | JSON access token (`AccesToken`) |
| `POST` | `/newuser` | Create an account with the local admin token |
| `GET` | `/time` | Current UTC time; no authentication required |
| `GET` | `/whoami` | JSON login name; requires a bearer token |
| `GET` | `/docs` | Interactive Swagger UI |
| `GET` | `/openapi.json` | OpenAPI 3.0 specification |
| `GET` | `/getdefaults?topic=todo` | Common JSON defaults for the requested topic; no authentication required |
| `POST` | `/addkey` | Store `datastore`/`key`/`value` with added date; returns `count` of keys; requires a bearer token |
| `DELETE` | `/delete` | Remove `datastore`/`key`; returns `deleted` count; requires a bearer token |
| `PATCH` | `/update` | Update `datastore`/`key`/`value`; returns `updated` count; requires a bearer token |
| `GET` | `/get` | Return `values` for `datastore`/`key` query params; requires a bearer token |
| `GET` | `/getdatastore` | Return all records for `datastore`; each has unique `id` and `added_at`; requires a bearer token |
| `GET` | `/keysindatastore` | Return all unique keys for `datastore`; requires a bearer token |
| `POST` | `/setupdatastore` | Configure uniqueness rules (`key_unique`, `value_unique`, `key_value_unique`) for a datastore; enforced on `/addkey`; requires a bearer token |
| `GET` | `/setupdatastore` | Return the configured uniqueness rules for a datastore; requires a bearer token |
| `GET` | `/getdatastorews` | WebSocket stream of datastore change events (add/delete); authenticate via `Authorization: Bearer` header or `token` query param; requires a bearer token |
| `GET` | `/refresh` | Force re-read settings from disk and invalidate all caches; no authentication required |
| `GET` | `/settings` | Get current settings (including web URL); requires a bearer token |
| `POST` | `/settings` | Update settings (port, admin_url, upstream_addr, upstream_id, log_requests, log_response, web); requires a bearer token |
| `POST` | `/datastore/access` | Update datastore read/write access lists; requires admin token in JSON body (`token`, `datastore`, `read`, `write`) |

Unsupported methods return `405 Method Not Allowed`.

Log in through APISIX:

```sh
curl -X POST http://192.168.100.227:9080/login \
  -H 'Content-Type: application/json' \
  -d '{"loginname":"alice","password":"<password>"}'
```

Create an account using the `admin_token` in `./data/secrets.json`:

```sh
curl -X POST http://192.168.100.227:9080/newuser \
  -H 'Content-Type: application/json' \
  -d '{"token":"<admin_token>","username":"alice","password":"<password>"}'
```

Use the returned `AccesToken` for `/whoami`:

```sh
curl http://192.168.100.227:9080/whoami \
  -H 'Authorization: Bearer <AccesToken>'
```

`/time` is public and does not require a token:

```sh
curl http://192.168.100.227:9080/time
```

`/whoami` also accepts the token directly in an `AccesToken` header.

## Datastore

`/addkey`, `/delete`, `/update`, and `/get` require a bearer token obtained from `/login`.
Keys are not unique within a datastore, so multiple records may share a key;
each record also stores its UTC `added_at` timestamp.

Store a key/value pair (returns how many records now exist for that key):

```sh
curl -X POST http://192.168.100.227:9080/addkey \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <AccesToken>' \
  -d '{"datastore":"app","key":"color","value":"blue"}'
```

Delete all records for a key:

```sh
curl -X DELETE http://192.168.100.227:9080/delete \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <AccesToken>' \
  -d '{"datastore":"app","key":"color"}'
```

Read all values for a key:

```sh
curl 'http://192.168.100.227:9080/get?datastore=app&key=color' \
  -H 'Authorization: Bearer <AccesToken>'
```

Read every record in a datastore:

```sh
curl 'http://192.168.100.227:9080/getdatastore?datastore=app' \
  -H 'Authorization: Bearer <AccesToken>'
```

Configure uniqueness rules for a datastore (enforced on `/addkey`):

```sh
curl -X POST http://192.168.100.227:9080/setupdatastore \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <AccesToken>' \
  -d '{"datastore":"app","key_unique":true,"value_unique":false,"key_value_unique":true}'
```

Available rules:
- `key_unique` — reject adding a record whose key already exists in the datastore
- `value_unique` — reject adding a record whose value already exists in the datastore
- `key_value_unique` — reject adding a record whose key+value combination already exists

When a rule is violated, `/addkey` returns `409 Conflict`. Rules are persisted per datastore and applied on every subsequent `/addkey`.

List all unique keys in a datastore:

```sh
curl 'http://192.168.100.227:9080/keysindatastore?datastore=app' \
  -H 'Authorization: Bearer <AccesToken>'
```

Returns `{"datastore":"app","keys":["color","name"]}` with all unique keys in that datastore.

Datastore change stream (WebSocket):

```sh
# Connect with bearer token in the Authorization header
python3 -c "
import websocket, json
ws = websocket.create_connection('ws://192.168.100.227:9080/getdatastorews?token=<AccesToken>')
print(ws.recv())
ws.close()
"

# Or pass the token as a query parameter
python3 testing/test_websocket.py \
  API_BASE_URL=ws://192.168.100.227:9080 \
  API_TOKEN=<AccesToken>
```

The server pushes JSON events for every add/update/delete on any datastore:

```json
{"action":"add","datastore":"app","key":"color","value":"blue","id":"abc123","added_at":"2026-11-27T13:54:00Z"}
{"action":"update","datastore":"app","key":"color","value":"green","id":"abc123","added_at":"2026-11-27T13:55:00Z"}
{"action":"delete","datastore":"app","key":"color","id":"abc123"}
```

Open the interactive API docs through APISIX at
`http://192.168.100.227:9080/docs`. Swagger UI loads its browser assets from
unpkg.com and the API definition from `/openapi.json`. Use its **Authorize**
button with the bearer token to try protected endpoints.

The APISIX [`oas-validator` plugin](https://apisix.apache.org/docs/apisix/plugins/oas-validator/)
validates requests against a specification; it does not generate a browser UI.

The APISIX Admin API key is used only for startup route synchronization. Use
HTTPS when sending passwords or bearer tokens over an untrusted network.
