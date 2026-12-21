---
name: apisix-service
description: Operate and extend the services exposed through APISIX in this Go repository. Use when configuring routes or upstreams, starting the server, calling APIs through the gateway, or troubleshooting APISIX synchronization.
---

# APISIX Service Operations

Use this skill for the Go Time service and its APISIX gateway integration.

## Architecture

- The Go application listens on the configured address, defaulting to `:8080`.
- APISIX forwards gateway requests to the configured upstream.
- The application synchronizes one upstream and seventeen routes at startup:
  `/time`, `/login`, `/whoami`, `/newuser`, `/addkey`, `/delete`, `/get`,
  `/getdatastore`, `/keysindatastore`, `/setupdatastore`, `/getdatastorews`,
  `/update`, `/getdefaults`, `/docs`, `/openapi.json`, `/refresh`, `/datastore/access`.
- The application uses the Admin API to synchronize resources; clients call the gateway data port.
- Secrets are stored outside source control under `./data/secrets.json`.
- Runtime defaults can be customized in `./data/settings.json`.

The default addresses are:

| Purpose | Default |
| --- | --- |
| APISIX Admin API | `http://192.168.100.227:9180/apisix/admin` |
| APISIX gateway | `http://192.168.100.227:9080` |
| Go upstream | Automatically detected local address on port 8080 |

Use environment variables instead of changing source defaults for another deployment.

## Start the Service

On first start, the application creates `./data/secrets.json` and generates a
local `admin_token` if one was not supplied. Configure the APISIX Admin API key
in the secrets file:

```json
{
  "adminkey": "<APISIX-ADMIN-API-KEY>",
  "admin_token": "<LOCAL-NEWUSER-ADMIN-TOKEN>"
}
```

You can instead set `APISIX_API_KEY`; it overrides the stored `adminkey` and is
saved to the file. `ALLDAY_ADMIN_TOKEN` can provide or override the
local account-creation token. The secrets file is created with mode `0600` and
is excluded by Git.

The optional `./data/settings.json` file configures runtime defaults:

```json
{
  "port": 8080,
  "admin_url": "http://192.168.100.227:9180/apisix/admin",
  "upstream_addr": "",
  "upstream_id": "go-time-upstream"
}
```

If the file is absent, these defaults are used. Leave `upstream_addr` blank to
select the local address used to reach the APISIX Admin API. The selected
address is logged at startup. Override the settings file path with
`SETTINGS_FILE`. In container deployments, ensure APISIX can reach the
detected container address, or configure a reachable `upstream_addr`.

Start the application:

```sh
go run ./cmd/api-collection
```

At startup, the application:

1. Loads secrets and runtime settings.
2. Creates or loads the local account and access-token stores.
3. Opens the configured listen socket.
4. Validates `APISIX_UPSTREAM_ADDR` and synchronizes the upstream and routes.
5. Begins serving HTTP requests after synchronization succeeds.

Startup fails if the API key or upstream configuration is invalid, or if the
Admin API cannot be reached. The configured listen address defaults to
`:8080`.

## Configuration

| Environment variable | Default | Purpose |
| --- | --- | --- |
| `APISIX_API_KEY` | secret store value | Admin API authentication |
| `ALLDAY_ADMIN_TOKEN` | generated and persisted | Local token required to create accounts |
| `APISIX_ADMIN_URL` | settings file value | Admin API base URL |
| `APISIX_UPSTREAM_ADDR` | settings file value | Go service address |
| `APISIX_UPSTREAM_ID` | settings file value | APISIX upstream ID |
| `LISTEN_ADDR` | `:<settings port>` | Go HTTP listen address |
| `APISIX_ROUTE_ID` | `1` | `/time` route ID |
| `APISIX_DOCS_ROUTE_ID` | `go-time-docs` | `/docs` route ID |
| `APISIX_OPENAPI_ROUTE_ID` | `go-time-openapi` | `/openapi.json` route ID |
| `APISIX_LOGIN_ROUTE_ID` | `go-time-login` | `/login` route ID |
| `APISIX_WHOAMI_ROUTE_ID` | `go-time-whoami` | `/whoami` route ID |
| `APISIX_NEWUSER_ROUTE_ID` | `go-time-newuser` | `/newuser` route ID |
| `APISIX_ADDKEY_ROUTE_ID` | `go-time-addkey` | `/addkey` route ID |
| `APISIX_DELETE_ROUTE_ID` | `go-time-delete` | `/delete` route ID |
| `APISIX_GET_ROUTE_ID` | `go-time-get` | `/get` route ID |
| `APISIX_GETDATASTORE_ROUTE_ID` | `go-time-getdatastore` | `/getdatastore` route ID |
| `APISIX_SETUP_DATASTORE_ROUTE_ID` | `go-time-setupdatastore` | `/setupdatastore` route ID |
| `APISIX_KEYS_IN_DATASTORE_ROUTE_ID` | `go-time-keysindatastore` | `/keysindatastore` route ID |
| `APISIX_GET_DATASTORE_WS_ROUTE_ID` | `go-time-getdatastorews` | `/getdatastorews` route ID |
| `APISIX_REFRESH_ROUTE_ID` | `go-time-refresh` | `/refresh` route ID |
| `APISIX_ACCESS_ROUTE_ID` | `go-time-access` | `/datastore/access` route ID |
| `APISIX_GETDEFAULTS_ROUTE_ID` | `go-time-getdefaults` | `/getdefaults` route ID |
| `SECRETS_FILE` | `./data/secrets.json` | Secret store path |
| `SETTINGS_FILE` | `./data/settings.json` | Runtime settings path |

`./data/settings.json` supports `port`, `admin_url`, `upstream_addr`, and
`upstream_id`. Environment variables override the corresponding settings.
The upstream address must be a host and port, optionally prefixed with
`http://` or `https://`. Paths, query strings, fragments, and credentials are
rejected.

Example:

```sh
APISIX_ADMIN_URL='http://apisix.example:9180/apisix/admin' \
APISIX_UPSTREAM_ADDR='http://10.0.0.20:8080' \
go run ./cmd/api-collection
```

Set `APISIX_API_KEY` through a private environment or secret store rather than
putting its value in a command that may be saved in shell history. Never print
or commit API keys or access tokens.

## Service Endpoints

Use the APISIX gateway data port, not the Admin API port, for application calls.

| Method | Gateway path | Authentication |
| --- | --- | --- |
| `POST` | `/login` | None |
| `POST` | `/newuser` | Local `admin_token` in JSON |
| `GET` | `/time` | None |
| `GET` | `/whoami` | Bearer token or `AccesToken` header |
| `GET` | `/docs` | None |
| `GET` | `/openapi.json` | None |
| `GET` | `/getdefaults?topic=todo` | None |
| `POST` | `/addkey` | Bearer token or `AccesToken` header |
| `DELETE` | `/delete` | Bearer token or `AccesToken` header |
| `GET` | `/get` | Bearer token or `AccesToken` header |
| `GET` | `/getdatastore` | Bearer token or `AccesToken` header |
| `GET` | `/keysindatastore` | Bearer token or `AccesToken` header |
| `POST` | `/setupdatastore` | Bearer token or `AccesToken` header |
| `GET` | `/setupdatastore` | Bearer token or `AccesToken` header |
| `GET` | `/getdatastorews` | Bearer token or `AccesToken` header (WebSocket) |
| `GET` | `/refresh` | Bearer token or `AccesToken` header |
| `POST` | `/datastore/access` | Admin token in JSON body |

Unsupported methods receive `405 Method Not Allowed`.

### Create a User

Use the `admin_token` from `./data/secrets.json` (or the value supplied through
`ALLDAY_ADMIN_TOKEN`) to create an account:

```sh
curl -X POST 'http://192.168.100.227:9080/newuser' \
  -H 'Content-Type: application/json' \
  -d '{"token":"<admin-token>","username":"alice","password":"<password>"}'
```

This endpoint can create accounts while the server is running. Avoid putting
the admin token or password directly in commands that may be saved in shell
history, and never expose either in logs.

### Log In

```sh
curl -X POST 'http://192.168.100.227:9080/login' \
  -H 'Content-Type: application/json' \
  -d '{"loginname":"alice","password":"<password>"}'
```

The successful JSON response has this shape:

```json
{"AccesToken":"<access-token>"}
```

Tokens expire after 60 minutes. A second login with the same credentials while
the token is still valid returns the same token; a new token is generated only
after expiry. Persisted token files contain a SHA-256 digest, not the token
value.

### Call a Protected Endpoint

Using a bearer token:

```sh
curl 'http://192.168.100.227:9080/whoami' \
  -H 'Authorization: Bearer <access-token>'
```

The service also accepts the token in the `AccesToken` header:

```sh
curl 'http://192.168.100.227:9080/whoami' \
  -H 'AccesToken: <access-token>'
```

### Datastore Endpoints

Store a key/value pair:

```sh
curl -X POST 'http://192.168.100.227:9080/addkey' \
  -H 'Authorization: Bearer <access-token>' \
  -H 'Content-Type: application/json' \
  -d '{"datastore":"app","key":"color","value":"blue"}'
```

Read values for a key:

```sh
curl 'http://192.168.100.227:9080/get?datastore=app&key=color' \
  -H 'Authorization: Bearer <access-token>'
```

Delete all records for a key:

```sh
curl -X DELETE 'http://192.168.100.227:9080/delete' \
  -H 'Authorization: Bearer <access-token>' \
  -H 'Content-Type: application/json' \
  -d '{"datastore":"app","key":"color"}'
```

Read all records for a datastore:

```sh
curl 'http://192.168.100.227:9080/getdatastore?datastore=app' \
  -H 'Authorization: Bearer <access-token>'
```

List unique keys:

```sh
curl 'http://192.168.100.227:9080/keysindatastore?datastore=app' \
  -H 'Authorization: Bearer <access-token>'
```

Configure uniqueness rules:

```sh
curl -X POST 'http://192.168.100.227:9080/setupdatastore' \
  -H 'Authorization: Bearer <access-token>' \
  -H 'Content-Type: application/json' \
  -d '{"datastore":"app","key_unique":true,"value_unique":false,"key_value_unique":true}'
```

Read configured rules:

```sh
curl 'http://192.168.100.227:9080/setupdatastore?datastore=app' \
  -H 'Authorization: Bearer <access-token>'
```

Uniqueness violations return `409 Conflict`.

### Public and Documentation Endpoints

```sh
curl 'http://192.168.100.227:9080/time'
curl 'http://192.168.100.227:9080/openapi.json'
```

Open `http://192.168.100.227:9080/docs` for Swagger UI.

### WebSocket Change Stream

`GET /getdatastorews` pushes JSON events for every add/delete on any datastore.
Authenticate via `Authorization: Bearer`, `AccesToken` header, or the `token`
query parameter:

```sh
curl -N 'http://192.168.100.227:9080/getdatastorews?token=<access-token>' \
  -H 'Authorization: Bearer <access-token>'
```

Event format:

```json
{"action":"add","datastore":"app","key":"color","value":"blue","id":"abc123","added_at":"2026-11-27T13:54:00Z"}
{"action":"delete","datastore":"app","key":"color","id":"abc123"}
```

## Add or Change a Route

When adding an endpoint:

1. Implement and test the HTTP handler in `internal/httpapi`.
2. Add the endpoint to `internal/httpapi/docs.go` when its contract should be
   documented.
3. Add a route ID environment variable and route entry in
   `cmd/api-collection/config.go`.
4. Add the environment variable to `.vscode/launch.json` if it needs to be
   supplied when debugging in VS Code.
5. Run `go test ./...` and restart the Go process so startup synchronizes the
   route.

The route payload created by `internal/apisix/Client.SyncRoute` is:

```json
{
  "name": "<route-name>",
  "uri": "<route-uri>",
  "upstream_id": "<upstream-id>"
}
```

The client uses `PUT`, making repeated startup synchronization idempotent.

## Direct APISIX Requests

To inspect a resource through the Admin API, use `X-API-KEY`. Make sure
`APISIX_API_KEY` is set in the shell; the application does not export the key
from `secrets.json` to your shell:

```sh
curl 'http://192.168.100.227:9180/apisix/admin/routes/<route-id>' \
  -H "X-API-KEY: $APISIX_API_KEY"
```

List routes or upstreams similarly:

```sh
curl 'http://192.168.100.227:9180/apisix/admin/routes' \
  -H "X-API-KEY: $APISIX_API_KEY"

curl 'http://192.168.100.227:9180/apisix/admin/upstreams' \
  -H "X-API-KEY: $APISIX_API_KEY"
```

Do not put the Admin API key in a route, an application token, or a public
configuration response. Use a protected connection to the Admin API when the
request crosses an untrusted network.

## Troubleshooting

- **Startup says the API key is missing:** Set `APISIX_API_KEY` or populate
  `adminkey` in `./data/secrets.json`.
- **Admin API request fails:** Verify `APISIX_ADMIN_URL`, network connectivity,
  the APISIX Admin API port, and `X-API-KEY`.
- **Startup says the upstream is invalid:** Supply a host and port, optionally
  with an `http://` or `https://` prefix, or leave it blank for automatic
  detection.
- **Gateway returns `404`:** Confirm the route was synchronized and that its URI
  exactly matches the requested path.
- **Gateway returns `502` or `503`:** Confirm the upstream is reachable from
  APISIX and the Go server is listening at the configured `LISTEN_ADDR`.
- **Login returns `503`:** No users exist yet. Create a user through
  `/newuser`.
- **Protected endpoint returns `401`:** Check that the token is not expired,
  has no extra whitespace, and is sent as `Bearer <token>` or `AccesToken`.
- **Uniqueness violation returns `409`:** A `key_unique`, `value_unique`, or
  `key_value_unique` rule was violated on `/addkey`.
- **Unknown JSON fields are rejected:** Handler decoders use
  `DisallowUnknownFields`; send exactly the documented request fields.

Use HTTPS for credentials and bearer tokens, and protect the Admin API
connection, outside a trusted network. Bind the Go service port to loopback or a
private network so clients cannot bypass APISIX and reach plain HTTP directly.
Browser WebSocket connections to `/getdatastorews` must be same-origin. The HTTP
handler redacts request/response bodies and sensitive query values from its own
access logs; still prefer bearer headers over query-string tokens.
