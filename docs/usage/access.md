---
type: HowTo
title: Database access
description: Least-privilege roles and credentials for Direct mode application databases.
order: 14
status: draft
---

# Database access

Direct mode reaches the application system database through the official MIT Go
client. The examples here are operator starting points for granting that client
the least privilege it needs. They are not a tested guarantee for every
PostgreSQL version, application, or extension, so verify them against a staging
copy before production. [Direct mode](direct.md) covers the manifest fields and
the operation list, and [ADR 0017](../adr/0017-direct-schema-generation-policy.md)
records the rule that Relay never migrates or adds objects to the application
database.

## Choose read or read-write first

A Direct connection defaults to `mode: read`. Read mode serves reads: workflow
queries, steps, aggregates, queues, schedules, application versions, keyed event
lookup, and metrics. Use `mode: read-write` only when the operator needs
lifecycle mutations, schedule changes, enqueue, send, workflow attribute
updates, bulk rewind, retention execution (guarded by the
`allow_unverified_delete` data-plane field; see
[Workflow retention](retention.md)), or recovery.

Use two roles when both are needed: a read-only role for observation and a
separate read-write role for the applications that require mutations. Do not
grant write access to every application because one needs it.

## PostgreSQL

### Role requirements

- A dedicated login role per application connection. It should not be a
  superuser, should not have `CREATEDB` or `CREATEROLE`, and should not own the
  `dbos` schema or its tables.
- `CONNECT` on the application database and `USAGE` on the `dbos` schema.
  No `CREATE` on the schema is needed, because Relay runs no DDL.
- Table privileges for the operations in use: `SELECT` for read mode, plus
  `INSERT`, `UPDATE`, and `DELETE` for read-write mode.
- A `pg_hba.conf` entry that allows the Relay host to connect as the role, with
  the TLS setting your PostgreSQL deployment requires.
- Grants issued by the object owner or a role with `GRANT OPTION`. A role with
  neither ownership nor `GRANT OPTION` cannot grant privileges on the owner's
  tables.

The examples below assume the database is `orders`, the DBOS schema is `dbos`,
and the application's owner role is `orders_owner`. Replace those names.

### Read-only role

```sql
CREATE ROLE relay_reader LOGIN PASSWORD 'replace-with-a-secret';

GRANT CONNECT ON DATABASE orders TO relay_reader;
GRANT USAGE ON SCHEMA dbos TO relay_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA dbos TO relay_reader;

-- Cover tables the application owner creates later.
ALTER DEFAULT PRIVILEGES FOR ROLE orders_owner IN SCHEMA dbos
  GRANT SELECT ON TABLES TO relay_reader;
```

### Read-write role

```sql
CREATE ROLE relay_writer LOGIN PASSWORD 'replace-with-a-secret';

GRANT CONNECT ON DATABASE orders TO relay_writer;
GRANT USAGE ON SCHEMA dbos TO relay_writer;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA dbos TO relay_writer;

-- Only needed when a write draws from a sequence.
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA dbos TO relay_writer;

ALTER DEFAULT PRIVILEGES FOR ROLE orders_owner IN SCHEMA dbos
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO relay_writer;
ALTER DEFAULT PRIVILEGES FOR ROLE orders_owner IN SCHEMA dbos
  GRANT USAGE, SELECT ON SEQUENCES TO relay_writer;
```

Keep `TRUNCATE`, `REFERENCES`, `TRIGGER`, and schema `CREATE` out of the grant.
Add a privilege only when a staging test shows a concrete need for it.

`ALTER DEFAULT PRIVILEGES FOR ROLE orders_owner` must be run by `orders_owner`
itself or by a role that is a member of it; a superuser can also run it. That is
a different requirement from `GRANT OPTION` on existing tables: `GRANT OPTION`
lets a role grant privileges on objects it can already access, but it does not
let the role change another role's default privileges.

Sequence grants matter only if a write inserts rows that draw from a sequence.
They are harmless otherwise. If a needed sequence privilege is missing, the
write fails with a permission error rather than changing data, so add it when a
staging test shows the need.

### Verify the grants

`relay doctor` is read-only and never prints a credential. With the manifest and
the control-plane database URL:

```bash
export RELAY_CONFIG=/etc/relay/relay.yaml
relay doctor --file "$RELAY_CONFIG" --database-url "$RELAY_DATABASE_URL"
```

Doctor's Direct checks include `data-plane.manifest[app]`,
`data-plane.registration[app]`, `data-plane.connectivity[app]`,
`direct.schema[app]`, `data-plane.read[app]`, `schedules[app]`, and
`data-plane.write[app]`. In `mode: read`, the write check passes because write
access is not required. In `mode: read-write`, it is skipped because Relay has
no non-destructive write probe; verify that mode with one safe mutation in
staging. See [Doctor preflight](doctor.md).

To inspect privileges without changing rows, connect as a role that can
`SET ROLE`:

```sql
SELECT has_table_privilege('relay_reader', 'dbos.workflow_status', 'SELECT');

SELECT
  has_table_privilege('relay_writer', 'dbos.workflow_status', 'SELECT') AS can_select,
  has_table_privilege('relay_writer', 'dbos.workflow_status', 'INSERT') AS can_insert,
  has_table_privilege('relay_writer', 'dbos.workflow_status', 'UPDATE') AS can_update,
  has_table_privilege('relay_writer', 'dbos.workflow_status', 'DELETE') AS can_delete;

SET ROLE relay_reader;
SELECT count(*) FROM dbos.workflow_status;
UPDATE dbos.workflow_status SET status = status WHERE false;  -- must fail

SET ROLE relay_writer;
UPDATE dbos.workflow_status SET status = status WHERE false;  -- UPDATE 0
```

A combined privilege string such as `'SELECT,INSERT,UPDATE,DELETE'` returns true
when any one of those privileges is held, not only when all are, so it does not
prove read-write access. Check each privilege separately, or combine them with
`AND`:
`has_table_privilege('relay_writer', 'dbos.workflow_status', 'SELECT') AND
has_table_privilege('relay_writer', 'dbos.workflow_status', 'INSERT') AND ...`.
The read-only check is a single privilege and is accurate as written.

The final check for a read-write role is one safe mutation through Relay against
a staging application, for example cancelling a test workflow or enqueueing a
test workflow on a throwaway application. Do not test writes against production.

## SQLite

SQLite has no roles or passwords. The credential is the database file path plus
the operating system permissions of the Relay process.

- Run Relay as a dedicated OS user. Do not run it as root.
- The Relay user must own the database file and its directory, or have
  equivalent write access, and must be able to traverse every directory on the
  path.
- The pinned Go client always opens SQLite through its own pool, which creates
  the parent directory when needed and applies PRAGMAs including
  `journal_mode = WAL` (`dbos-inc/dbos-transact-golang`, tag `v1.11.0`, commit
  `a3d4f8cbcf05`, `dbos/internal/sysdb/sqlite_pool.go`). Relay's `mode: read`
  gates Relay's own mutations; it does not open SQLite read-only.
- Both modes therefore need write access to the database file, to its `-wal`
  and `-shm` sidecars, and to the directory that holds them. A read-only
  filesystem or a `chmod 440` database is not supported by the pinned client:
  the pool fails when it sets WAL or creates the sidecars.
- Keep the permissions tight, for example:

  ```bash
  chown relay:relay /srv/dbos/orders.db
  chown relay:relay /srv/dbos
  chmod 750 /srv/dbos
  chmod 640 /srv/dbos/orders.db
  ```

  The file is owner-readable and owner-writable, and the directory is writable
  by its owner only. Do not give other users write access.
- Use the SQLite URL form the Go SDK accepts, for example
  `sqlite:/path/to/app.db` (`Config.DatabaseURL` in `dbos/dbos.go`, same tag and
  commit).

For a staging copy, stop or quiesce the application first, then use SQLite's
backup API rather than a plain `cp`. A running WAL database can hold committed
data in the `-wal` file, and a file copy can miss it or capture a torn state.
With the `sqlite3` shell:

```bash
sqlite3 /srv/dbos/orders.db ".backup '/tmp/orders-staging.db'"
export ORDERS_DB_URL="sqlite:/tmp/orders-staging.db"
relay doctor --file "$RELAY_CONFIG" --database-url "$RELAY_DATABASE_URL"
```

The variable name must match the `connection_string_from` entry in the manifest.
The copy is opened by the same client, so give the Relay user ownership and
write access to the copy and its directory as well.

If you must copy files instead, stop the application, checkpoint with
`PRAGMA wal_checkpoint(FULL)`, and copy the database together with any `-wal`
and `-shm` sidecars.

Then run one safe mutation against the copy through Relay. SQLite-compatible
engines such as Turso are not covered by Relay's tests; verify them separately.

## Handling the credential

- Pass the URL through `connection_string_from` (an environment variable or a
  secret file) or `${ENV_VAR}` expansion. Never commit it to `relay.yaml` or a
  repository.
- A secret file should be readable only by the Relay user, for example
  `chmod 600` and owned by that user. Environment variables can be visible to
  other processes under the same OS user, so a secret file is stricter.
- Give each application its own credential so one leak does not reach the fleet.
- Relay reads the connection settings at startup. Rotate the secret, update the
  file or environment, and restart Relay.
- `RELAY_INTERNAL_SECRET` protects the probe endpoint and peer forwarding. It is
  a separate secret from the application database credential.

## What Relay does not do

- It does not run migrations, DDL, or arbitrary SQL against the application
  database, and it adds no Relay-owned tables, columns, indexes, triggers,
  functions, or configuration to it.
- It does not store the application database URL in Relay's own database.
- It does not grant or create database roles. The role and its grants are an
  operator action.
- It does not migrate its own control-plane database with the application
  role. Relay's control-plane migrations use Relay's own database URL and are
  covered in [Operations and migrations](operations.md).
