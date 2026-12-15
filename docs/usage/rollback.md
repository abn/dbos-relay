---
type: Runbook
title: Rollback procedures
description: Operational rollback for Relay control-plane migrations and Direct cutover recovery, with tested embedded SQLite output and operator-only boundaries.
order: 12
status: stable
tags: [rollback, migration, runbook, operations]
---

# Rollback procedures

This runbook covers two rollback scenarios:

1. **Control-plane migration rollback** -- reverting a Relay schema migration
   using SQLite. This section is tested hermetically with the Relay binary
   and real captured output.
2. **Direct cutover rollback** -- restoring a prior control plane and
   application state after a Direct mode cutover. This section distinguishes
   what Relay can verify locally from operator-only restore steps.

See [Operations and migrations](operations.md) for the full migration
procedure, [Direct mode](direct.md) for the Direct mode configuration,
[Migrating from Conductor](from-conductor.md) for the cutover guide, and
[Doctor preflight](doctor.md) for post-rollback verification.

## Before rollback

Regardless of the scenario, take these steps first:

1. **Snapshot the Relay control-plane database.** Whether PostgreSQL or
   embedded SQLite, take a full backup before any rollback action.
2. **Snapshot the application system database.** If the application uses
   Direct mode, its system database holds workflow state that Relay controls.
3. **Record the current state.** Note the prior control plane URL and key
   (Attached mode), or the Direct data-plane manifest entry and the
   application's system database schema version.
4. **Stop mutations.** Stop the application (or remove the `data_plane`
   entry from `relay.yaml` and restart Relay so the Direct data plane is no
   longer registered) before taking any rollback action. This prevents
   Relay from issuing further lifecycle operations against the application
   database or the control plane.

## Control-plane migration rollback

This procedure is tested against the current Relay binary using an isolated
temporary directory. The commands below use an absolute binary path and an
explicit SQLite `--database-url` so the test cannot touch a real database,
regardless of the environment.

### Prerequisites

Build the Relay binary from the current source tree:

```bash
go build -o /tmp/relay-bin ./cmd/relay
```

### Step 1: Create an isolated temporary directory

```bash
TEST_DIR=$(mktemp -d /tmp/relay-rollback-XXXXXX)
DB_URL="sqlite://$TEST_DIR/relay.db"
```

Do not use `--embedded` for this test. The `--embedded` flag resolves to
`sqlite://./data/relay.db` relative to the current directory, and it only
engages when neither `--database-url` nor `RELAY_DATABASE_URL` is set. To
guarantee isolation, use an explicit `--database-url` with a unique temporary
path.

### Step 2: Check the initial state

```bash
unset RELAY_DATABASE_URL
/tmp/relay-bin migrate --database-url "$DB_URL" status
```

```
version=0 dirty=false
```

The database starts at version 0 with no dirty flag.

### Step 3: Apply migrations

```bash
/tmp/relay-bin migrate --database-url "$DB_URL" up
```

```
database migrations applied successfully
```

### Step 4: Verify the migrated state

```bash
/tmp/relay-bin migrate --database-url "$DB_URL" status
```

```
version=10 dirty=false
```

The database is now at version 10, the latest embedded migration.

### Step 5: Roll back one step

```bash
/tmp/relay-bin migrate --database-url "$DB_URL" down
```

```
rolled back 1 migration step(s) successfully
```

### Step 6: Verify the rollback

```bash
/tmp/relay-bin migrate --database-url "$DB_URL" status
```

```
version=9 dirty=false
```

The database is now at version 9, one step below the previous state.

### Step 7: Re-apply the migration

```bash
/tmp/relay-bin migrate --database-url "$DB_URL" up
```

```
database migrations applied successfully
```

### Step 8: Confirm the final state

```bash
/tmp/relay-bin migrate --database-url "$DB_URL" status
```

```
version=10 dirty=false
```

The database is back at version 10. The full cycle -- apply, roll back,
re-apply -- completes without errors.

### What this proves

This run proves that:

- `relay migrate --database-url <sqlite-url> up` applies all pending
  migrations against a SQLite database.
- `relay migrate --database-url <sqlite-url> down` rolls back the most
  recent migration step.
- `relay migrate --database-url <sqlite-url> status` reports the current
  version and dirty flag.
- A migration can be rolled back and re-applied without leaving the
  database in a dirty state.

### What this does not prove

- Rolling back multiple steps at once. Use `relay migrate down` repeatedly
  for each step, or pass `--steps N`.
- Rolling back against a PostgreSQL control-plane database. The `.down.sql`
  files differ between PostgreSQL and SQLite in several migrations, so
  SQLite rollback is tested only on embedded SQLite. PostgreSQL down
  migrations must be tested on the target PostgreSQL engine before
  production use.
- Rolling back a migration that has already been observed by running Relay
  instances. Stop all Relay instances before rolling back.

## Direct cutover rollback

Direct mode cutover rollback has two parts: restoring the application state
and restoring the control plane. Relay cannot verify either restore on its
own.

### Stop the application

Stop the application process first. This is a prerequisite for any database
restore. Restoring an application system database snapshot while the
application is running risks data loss and inconsistent state.

### Restore the application snapshot

Take the application system database snapshot before the cutover. Restoring
the whole snapshot discards **all writes since the snapshot**, not just
Direct-mode changes. Workflow state, schedules, and executor leases written
after the snapshot are lost. Relay does not manage application database
snapshots; this is an operator action.

1. Stop the application.
2. Restore the application system database from the snapshot taken before
   the cutover.
3. Confirm the application is stopped and the restore completed.

**Operator action.** Relay cannot restore an application database. This
step is outside Relay's scope.

### Remove the data-plane entry (if needed)

If the Direct data-plane connection should no longer be used:

1. Edit `relay.yaml` and remove or comment out the `data_plane` entry for
   the application.
2. Stop Relay if it is running.
3. Start Relay with the updated manifest:

   ```bash
   export RELAY_CONFIG=/etc/relay/relay.yaml
   relay serve
   ```

4. Restart the application.
5. Verify the Direct/Hybrid data plane is no longer registered by running
   `relay doctor` against the updated manifest. The doctor report should
   show no data-plane checks for the removed application.

**Important:** Removing the `data_plane` entry from the manifest while Relay
is running does nothing. Data-plane registration happens at `relay serve`
startup via `RELAY_CONFIG`. The manifest edit requires a Relay restart.
`relay apply` provisions control-plane records but does not register or
remove data-plane connections. Removing the entry does not cause the
application to disappear from Relay's console; the control-plane application
record remains. Removing the manifest entry stops Relay from creating a
Direct client for the application on the next startup.

### Restore the prior control plane

If you have a prior control plane (Conductor or a previous Relay deployment):

1. Restore the prior control plane from its backup.
2. Point the application back at the prior control plane:

   ```bash
   export DBOS__CLOUD=true
   export DBOS__CONDUCTOR_APP_NAME=checkout
   export DBOS__CONDUCTOR_URL=wss://prior-control-plane.example.com
   export DBOS__CONDUCTOR_KEY=...
   ```

3. Start the application once the prior control plane is reachable.
4. Verify the application reports to the prior control plane.

**Operator action.** Relay cannot restore a prior control plane. This step
requires the operator to have a working backup of the previous control plane
and its configuration.

### Important warnings

- **Workflow mutations already performed remain in the application database.**
  If Relay performed cancel, resume, fork, rewind, or delete operations
  through Direct mode before the rollback, those changes are in the
  application system database. Removing the data-plane entry does not undo
  them. If the application snapshot covers these changes, restoring the
  snapshot discards them along with all other post-snapshot writes.
- **Relay cannot re-enable a proprietary connector.** If the application
  uses a post-split SDK that no longer contains the Conductor connector,
  Relay cannot restore the prior control plane connection. The application
  will continue executing durable workflows, but there will be no control
  plane until a prior control plane is restored.
- **Hybrid mode considerations.** If the application was using `hybrid` mode,
  removing the data-plane entry leaves the application on the executor path
  only. Ensure the executor is reachable before removing the data-plane
  entry.

## Dirty migration state recovery

If a migration fails mid-execution, the database marks
`schema_migrations.dirty = true` and Relay refuses to start or apply further
migrations:

```text
running migrations: database schema is dirty at version <N>: resolve conflicts and run 'relay migrate force --version <N> --confirm'
```

Recovery steps:

1. Stop all Relay instances.
2. Inspect the database state to identify the failed migration.
3. Resolve the underlying schema error.
4. Choose the target version `<N>` for the `force` command. This is the
   version the database should report after the failed migration is resolved.
   It must be a version whose migrations have been applied and verified. Do
   not choose a version whose migrations have not been resolved.
5. Reset the dirty flag:

   ```bash
   ./bin/relay migrate force --version <N> --confirm
   ```

   Note that `migrate force` only writes the forced version and clears the
   dirty flag. It does not undo partially applied SQL. The schema must be
   manually corrected before forcing the version. After forcing, verify the
   schema state by running `relay migrate status` and inspecting the
   database.
6. Restart Relay.

`relay migrate force` is for clearing a dirty migration state, not a routine
rollback. Use `relay migrate down` for normal rollback.

## Post-rollback verification

After any rollback, run these checks. Use the same database selector
(`--database-url` or `--embedded`) and environment as the earlier commands.

1. **Doctor preflight:**

   ```bash
   relay doctor
   ```

   Verify no errors or warnings remain.

2. **Migration status** (using the same isolated database as the migration
   test):

   ```bash
   /tmp/relay-bin migrate --database-url "$DB_URL" status
   ```

   Confirm the version matches the expected state and `dirty=false`.

3. **Application health:** Verify the application is reporting to the
   correct control plane and workflows are visible.

4. **Read check:** List workflows to confirm the control plane is fully
   functional. This is a read check, not a mutation. Test one real safe
   mutation (for example, cancelling a test workflow) in staging before
   relying on mutations in production.

See [Doctor preflight](doctor.md) for the full doctor command reference.
