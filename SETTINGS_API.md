# Settings API Usage

## GET /settings

Returns the current runtime settings from `./data/settings.json`.

```bash
curl -s http://localhost:8080/settings \
  -H 'Authorization: Bearer <access_token>'
```

**Response:**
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

## POST /settings

Updates settings in `./data/settings.json`. Accepts a JSON object with optional fields. Only provided fields are changed.

```bash
curl -s -X POST http://localhost:8080/settings \
  -H 'Authorization: Bearer <access_token>' \
  -H 'Content-Type: application/json' \
  -d '{"web":"http://localhost:3000/"}'
```

**Updatable fields:**
| Field | Type | Description |
|-------|------|-------------|
| `port` | int | HTTP listen port (1-65535) |
| `admin_url` | string | APISIX Admin API URL |
| `upstream_addr` | string | Upstream address (empty = auto-detect) |
| `upstream_id` | string | Upstream ID in APISIX |
| `log_requests` | bool | Enable request logging |
| `log_response` | bool | Enable response body logging |
| `web` | string | Web interface URL for todo data |

**Behavior:**
- Creates a timestamped backup (`settings.json.YYYYMMDD-HHMMSS`) before changes
- Applies runtime changes immediately (e.g., `log_requests`, `log_response`)
- Returns the full updated settings object
- Returns `400 Bad Request` for invalid values (e.g., port out of range)
- If no field actually changes, no backup is created and file is untouched

## Example: Update multiple settings

```bash
curl -s -X POST http://localhost:8080/settings \
  -H 'Authorization: Bearer <access_token>' \
  -H 'Content-Type: application/json' \
  -d '{
    "port": 9090,
    "log_requests": false,
    "web": "https://my-todo-app.example.com/"
  }'
```

## Environment Variable Override

Settings can also be overridden via environment variables:
- `LISTEN_ADDR` → port
- `APISIX_ADMIN_URL` → admin_url
- `APISIX_UPSTREAM_ADDR` → upstream_addr
- `APISIX_UPSTREAM_ID` → upstream_id
- `APISIX_DATASTORE_LOG_REQUESTS` → log_requests
- `APISIX_DATASTORE_LOG_RESPONSE` → log_response
- `APISIX_WEB_URL` → web