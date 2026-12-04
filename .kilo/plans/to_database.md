# Migrate datastore (todo) to RDBMS

## Goal

Move the file-backed `todo` datastore model to an RDBMS while preserving
users, lists (keys), items (values), uniqueness rules, and read/write access grants.

## Domain model

- `users`: login accounts.
- `datastores`: named spaces (default `todo`), managed via admin token.
- `records`: rows with `id`, `datastore`, `key` (list name), `value` (item), `added_at`.
- `access_lists`: per-datastore read/write grants for users.

## Proposed schema

```sql
CREATE TABLE users (
  id TEXT PRIMARY KEY,
  username TEXT UNIQUE NOT NULL,
  password_hash TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE datastores (
  id TEXT PRIMARY KEY,
  name TEXT UNIQUE NOT NULL,
  created_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE records (
  id TEXT PRIMARY KEY,
  datastore_id TEXT NOT NULL REFERENCES datastores(id) ON DELETE CASCADE,
  key TEXT NOT NULL,
  value TEXT NOT NULL,
  added_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE datastore_access (
  datastore_id TEXT NOT NULL REFERENCES datastores(id) ON DELETE CASCADE,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  can_read BOOLEAN NOT NULL DEFAULT false,
  can_write BOOLEAN NOT NULL DEFAULT false,
  PRIMARY KEY (datastore_id, user_id)
);

CREATE TABLE datastore_rules (
  datastore_id TEXT PRIMARY KEY REFERENCES datastores(id) ON DELETE CASCADE,
  key_unique BOOLEAN NOT NULL DEFAULT false,
  value_unique BOOLEAN NOT NULL DEFAULT false,
  key_value_unique BOOLEAN NOT NULL DEFAULT false
);
```

## Migration steps

1. Create tables and indexes (`records(datastore_id,key)`, `records(datastore_id,value)`).
2. Load existing JSON datastores and records; insert with original IDs/timestamps.
3. Load access lists; map usernames to user IDs; insert grants.
4. Load rules; insert per datastore.
5. Switch service layer to SQL-backed implementation behind existing `Datastore` interface.
6. Keep file store as fallback/backup during rollout.

## Uniqueness handling

Enforce via indexes based on `datastore_rules`:
- `key_unique`: unique `(datastore_id,key)`
- `value_unique`: unique `(datastore_id,value)`
- `key_value_unique`: unique `(datastore_id,key,value)`

Apply rules at write time and via DB constraints where possible.

## Risks

- Access lists currently keyed by username strings; migration must resolve missing users.
- Concurrency: replace file locks with DB transactions.
- Backward compatibility: preserve API shapes and WebSocket events.

## Validation

- Round-trip tests for add/get/update/delete.
- Access grant enforcement tests.
- Migration dry-run comparing record counts and checksums.
