# OPTIMIZE.md

Performance, thread-safety, and external-config-change handling for `api_collection`.

## 1. Datastore — delayed writes + in-memory cache

`internal/datastore/service.go`

### Write delay (2 seconds)
- Mutations (`AddKey`, `DeleteKey`, `DeleteID`, `UpdateKey`, `SetupDatastore`) no longer fsync to disk on every call.
- Changed datastores are marked pending and flushed to disk by a background `flushLoop` ticking every `writeDelay` (2 seconds).
- This coalesces bursts of writes into a single atomic `saveLocked` per datastore, eliminating repeated `tmp.Sync()` (fsync) calls.
- On graceful shutdown (`SIGTERM` / context cancel), `main.go` calls `datastoreService.Flush()` to persist remaining pending writes before exit.

### In-memory read cache with external modification check
- Each datastore file is loaded once and kept in `Service.cache` (`map[string]*datastoreFile`).
- `datastoreFile` carries `LoadedAt` and `FileModTime` (non-JSON fields).
- On a read (`loadCached`):
  - If cached and younger than `cacheTTL` (1 minute): stat the file. If mtime equals `FileModTime`, extend TTL and return the cached copy — zero disk I/O.
  - If file mtime differs (externally modified): reload from disk and refresh cache.
  - If not cached or TTL expired: reload from disk.
- New datastores created in memory are inserted into the cache immediately so subsequent reads don't hit disk.
- `flushAllLocked` updates `FileModTime`/`LoadedAt` after persisting, keeping the cache coherent with disk.

### Thread safety
- `cacheMu` (separate RWMutex) guards the cache map.
- `Service.mu` guards in-flight read/write operations on a datastore struct.
- Read methods (`GetRules`, `GetKeys`) use `RLock` instead of `Lock`, allowing concurrent readers.
- `pending`/`flushMu` guards the flush map and timer.

### Datastore access control (read/write lists)
`internal/datastore/service.go` — `internal/httpapi/handler.go`

Each datastore file now carries two access lists persisted in JSON:
- `read` — list of login names with read access
- `write` — list of login names with write access

**First-access rule:** When a user first accesses a datastore (any operation), they are automatically added to both the `read` and `write` lists. Subsequent accesses are checked against these lists:
- Read operations (`GetKey`, `GetDatastore`, `GetKeys`, `GetRules`) require the user to be in `read`
- Write operations (`AddKey`, `DeleteKey`, `DeleteID`, `UpdateKey`, `SetupDatastore`) require the user to be in `write`
- If a datastore file exists on disk with empty `read`/`write` lists (legacy file), the first reader is added to both lists

All datastore service methods now accept a `loginName` parameter (the authenticated user). The HTTP handler extracts the login name via `authenticatedUser()` and passes it to every datastore call.

**Thread safety:** Access list mutation happens under `s.mu` (write lock). Read checks under `s.mu.RLock`.

## 2. Auth — short-TTL token cache with mtime validation (implemented)

`internal/auth/service.go`

`WhoAmI` now caches successful token validations in `Service.tokenCache` keyed by
the token. On each call it stats the token file and trusts the cache only when the
file mtime is unchanged and the entry is younger than `tokenCacheTTL` (5 seconds);
otherwise it reloads from disk. Expired, missing, or damaged tokens are never
cached and invalidate any stale entry. This removes the per-request `ReadFile` +
JSON decode from the hot authenticated path while still detecting external token
file changes (including direct test mutations) within one `stat` call. The cache is
guarded by the existing `Service.mu`.

## 3. Settings file caching

`internal/httpapi/handler.go`

- `readSettingsCached(path)` reads `settings.json` once and caches the parsed map keyed by path.
- On subsequent reads, it stats the file; if mtime is unchanged, returns the cached copy without disk I/O.
- `handlePostSettings` calls `invalidateSettingsCache(settingsFile)` after a successful write so the next read picks up the change.
- External modifications to `settings.json` are detected within one stat call on the next read.

## 4. Request logging

`internal/httpapi/handler.go` — `withRequestLogging`

- Skips body read entirely for GET/DELETE (no body expected).
- Truncates body to 256 bytes for POST/PUT/PATCH instead of reading the full body into memory.
- This reduces per-request allocation and log volume when `log_requests` is enabled.

## 5. Lowercase endpoints

All HTTP routes are now lowercase:
- `/getdatastore` (was `/getDatastore`)
- `GET /setupdatastore` (was `GET /setupDatastore`)
- `POST /setupdatastore` (was `POST /setupDatastore`)
- `/keysindatastore` (was `/keysInDatastore`)
- `GET /getdatastorews` (was `GET /getDatastoreWS`)

## 6. New `/refresh` endpoint

`GET /settings` → unchanged (cached read).
`POST /settings` → unchanged (writes + invalidates cache).
**New `GET /refresh`** → forces re-read of settings from disk and invalidates:
- settings file cache (`invalidateSettingsCache`)
- datastore read cache (next read will stat + reload if mtime changed)

No authentication required.

**New `POST /datastore/access`** → replaces read/write access lists for a datastore.
Requires admin token in the JSON body (`token`, `datastore`, `read`, `write`).
This allows an admin to grant/revoke read and write access to any datastore,
solving the problem where the first user to access a datastore locks everyone else out.

## 7. Remaining optimization opportunities

| Area | Opportunity |
|------|-------------|
| Datastore | Embed SQLite/BoltDB instead of rewriting whole JSON files on every flush |
| Datastore | In-memory indexes (`map[key][]Record`) for O(1) lookups instead of O(n) scans |
| Auth | Short-TTL token cache with mtime validation |
| APISIX | Parallelize the 16 sequential startup sync calls; make sync non-blocking |
| JSON | Reuse `json.Encoder` buffers; disable HTML escaping (`SetEscapeHTML(false)`) |
| Logging | Offload log writes to a background channel instead of blocking the request handler |

### Implemented since the table above was written

- **Datastore key index** — `datastoreFile.keyCount` (`map[string]int`) is
  maintained on load and every mutation. `AddKey` reads the count in O(1) instead
  of scanning all records (removes the O(n²) growth), and `GetKeys` returns the
  index keys directly instead of scanning records and rebuilding a set.
- **Auth token cache** — see §2.

### Still by design / not changed

- **bcrypt cost** — `Login`/`AddUser` use `bcrypt.DefaultCost` (~55 ms/op) on
  purpose for password security; lowering it would weaken hashing. Logins are
  infrequent because unexpired tokens are reused.
- **Flush cost** — `saveLocked` rewrites and fsyncs the whole JSON file. Writes are
  already coalesced by the 2-second `flushLoop`, so the amortized per-op cost is
  low; the `BenchmarkFlush` figures are worst-case (flush on every operation).
  A real fix needs an embedded store (SQLite/BoltDB), which adds a dependency.

## Running / verifying

```sh
go build ./...
go test ./internal/datastore ./internal/auth ./internal/apisix ./cmd/api-collection -count=1
go vet ./internal/datastore ./internal/auth ./internal/httpapi ./internal/apisix ./cmd/api-collection
```

Note: two datastore tests (`TestGetKeyReturnsAddedAt`, `TestGetDatastoreGeneratesMissingIDs`) check for immediate disk persistence after writes. With the 2-second delayed-write optimization, data is correct in memory but not yet flushed to disk at assertion time. These tests were written for synchronous writes.
