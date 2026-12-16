---
type: Guide
title: Upgrading to schema generation 142
description: Move a Direct mode deployment from an earlier DBOS system database generation to 142, upgrading the application schema and the Relay control plane as separate steps.
order: 17
status: draft
---

# Upgrading to schema generation 142

This runbook is for an operator whose Direct mode applications are on an earlier
DBOS system database generation and who is moving to a Relay release whose
Direct engine requires generation 142. Two databases are involved and they have
different owners:

- The **application system database** belongs to the application. Its DBOS SDK
  migrates it, and Relay never runs migrations, DDL, or arbitrary SQL against
  it ([ADR 0017](../adr/0017-direct-schema-generation-policy.md)).
- The **Relay control-plane database** belongs to Relay. The Relay binary
  migrates it, and a binary cannot run against a newer Relay schema than the
  one it embeds ([Operations and migrations](operations.md)).

Upgrade them as separate steps, with a separate snapshot and rollback path for
each.

## Before you start

Read [Supported SDKs](supported-sdks.md) and [ADR
0017](../adr/0017-direct-schema-generation-policy.md) for the generation policy,
and [Direct mode](direct.md) for the data-plane configuration.

- **Legacy line.** Applications at schema 123 through 125 can stay on the
  previous Relay release line during a bounded transition. That line remains
  the legacy path for at least six months after this release ships, receives
  fixes and not features, and has its sunset date in the release notes. Those
  applications do not have to upgrade now.
- **One control plane.** One control plane should own an application at a
  time. Stop the previous control plane for the application during the
  maintenance window so two planes do not issue recovery or mutations for the
  same application.
- **Control-plane metadata.** Relay's API keys, roles, alert rules, and audit
  history are Relay-owned and are not imported from Conductor. Recreate what
  the deployment needs after a cutover; see [Migrating from
  Conductor](from-conductor.md#what-moves-and-what-does-not).
- **Credentials.** Keep the application database URL in `connection_string_from`
  or an environment expansion, never in the committed manifest.

## Order of operations

1. Snapshot the application system database and the Relay control-plane
   database, and test the restores.
2. Open a maintenance window with one control plane owning each application.
3. Upgrade the application system database with its DBOS SDK's system schema
   migration command.
4. Upgrade or cut over the Relay control plane as a separate step.
5. Configure the Direct manifest entry and verify it with `relay doctor` and in
   staging.
6. Enable `mode: read-write` when mutations are needed, and restart Relay.
7. Opt into delete or row-deleting retention with `allow_unverified_delete` only
   after verifying archive and external-object state, and restart Relay. If you
   need both changes, make them before one restart.
8. Restart Relay after the schema and application cutovers as well. A running
   process keeps the schema generation and data-plane settings it read at
   startup.
9. Keep the snapshots and the [rollback runbook](rollback.md) ready.

The sections below cover each step in detail.

## Identify each application's generation

Run doctor against the manifest and the Relay control-plane URL:

```bash
export RELAY_DATABASE_URL="postgres://relay:...@db.example.com:5432/relay?sslmode=require"
export RELAY_CONFIG=relay.yaml

relay doctor --file "$RELAY_CONFIG" --database-url "$RELAY_DATABASE_URL"
```

For each configured application, `direct.schema[app]` reports the required
generation, the detected generation when the SDK client can confirm it, and a
remedy. When the client cannot report the exact version, the check warns that
it could not confirm it instead of naming one. The same generation appears in
the server log at client initialization: a below-floor database logs `failed
eager data-plane client initialization` and is retried with `failed lazy
data-plane client initialization`.

Then choose by cohort:

| Detected generation | Decision |
| --- | --- |
| 142 | Ready for this release. |
| 123 through 125 | Stay on the previous Relay release line, or upgrade the application to 142 and move to this release. |
| 130 or an intermediate generation | Upgrade the application to 142. There is no per-generation runtime. |
| Above 142 | Not supported. Reads may be tolerated, but Direct mutations fail closed with HTTP 409 Conflict. Stay on the current Relay release until a newer generation is supported. |
| Below 123 | Use Attached mode if the SDK still contains the public connector, or upgrade the application. |

## Upgrade the application schema

Relay does not migrate the application database. Use the system schema
migration command that ships with the application's own DBOS SDK, at the
version the application runs. The command name differs between languages and
between SDK releases, so this runbook does not name one: follow the SDK's
documentation for the installed version. Relay cannot run the command, wrap it,
or verify its result beyond reconnecting afterwards.

The SDK must first contain the migrations to 142. That means an application
running Go `v1.11.0`, Python `3.8.0`, or TypeScript `v5.8`, which are the same
generation. An application at schema 123 or 130 whose installed SDK is older
cannot migrate to 142 with that SDK: upgrade the application to an SDK release
that contains the migrations, following that SDK's upgrade notes, and then run
its system schema migration command. Java is not a Direct target: Java `1.4.0`
is at schema 130, and Java `1.2.0` remains the Attached ceiling at schema 114
([Supported SDKs](supported-sdks.md)).

1. Snapshot the application system database and test the restore.
2. Stop the application, or put it into the maintenance state its SDK
   migration procedure expects.
3. Run the SDK's system schema migration command until the database is at 142.
4. Confirm the reported generation with the SDK's own tooling before starting
   Relay against it.

An application at 123 through 125 that is not upgraded stays on the
previous Relay release line. A database at 130 or an intermediate generation is
a waypoint: upgrade it to 142 rather than expecting this Relay release to serve
it.

## Upgrade the Relay control plane

The Relay control-plane schema is independent of the application schema. Do
this after the application snapshot, and keep it a separate step so a failure
in one is not confused with the other.

1. Snapshot the Relay control-plane database if it was not taken before the
   maintenance window, and record its current migration version with `relay
   migrate status`.
2. Stop every Relay instance that shares the control-plane database.
3. Deploy the new Relay binary and apply its migrations, either explicitly or
   by starting the server:

   ```bash
   relay migrate --database-url "$RELAY_DATABASE_URL" up
   ```

   `relay serve` also applies pending migrations at startup unless
   `--skip-migrations` is set.

4. Keep the previous binary and its snapshot until the new deployment is
   verified. An older binary refuses to start against the newer schema.

## Configure and verify the Direct connection

1. Edit each `data_plane` entry in `relay.yaml`: set `integration: direct` (or
   `hybrid`), keep `mode: read` for the first pass, and point the entry at the
   application database with `connection_string_from` or an environment
   expansion. `mode` gates the database connection only. In `hybrid`, a live
   executor still serves operations, including mutations, whatever `mode`
   says, so use `integration: direct` when the first pass must be mutation-free.
2. Start Relay with `RELAY_CONFIG` pointing at the manifest. `relay apply`
   provisions control-plane records but does not register data-plane
   connections; `relay serve` registers them at startup.
3. Run doctor again and confirm `direct.schema[app]` passes and
   `data-plane.read[app]` succeeds.
4. In staging, read a workflow, its steps, its queue, and its schedule through
   the console or the API.
5. Restart Relay after any application schema change or restore. The schema
   version is captured at client initialization, and a running process does
   not detect a change.

## Enable read-write and deletes

`mode: read` is the default and gates the database path: a read-only Direct
connection fails closed for database mutations. It does not gate
executor-dispatched operations, so a `hybrid` entry with a live executor can
still mutate while the database entry is read-only. Enable `mode: read-write`
when the operator needs database lifecycle changes, schedule changes, enqueue,
send, retention, or recovery:

1. Set `mode: read-write` on the entry and restart Relay.
2. Test one safe mutation and one recovery scenario in staging.
3. Explicit delete and row-deleting retention are refused by default with HTTP
   409 Conflict, because the public client cannot see `archive_pending` state
   or external-object ownership. `allow_unverified_delete` is read at startup
   like the rest of the data-plane entry. After verifying that the application
   has no rows with `archive_pending` set and no external objects, and that
   their cleanup is handled by the application's tooling, set
   `allow_unverified_delete: true` and restart Relay. If you enable both, make
   both changes before one restart. See [Workflow retention](retention.md) and
   [Direct mode](direct.md).

## Rollback

Snapshots are the primary rollback. The Relay control-plane migration rollback
and the Direct cutover boundaries are covered in [Rollback
procedures](rollback.md); [Operations and migrations](operations.md) covers
`relay migrate down` and dirty-state recovery.

- **Application schema.** A migration run with the SDK is an application
  change. Restore the application snapshot to undo it, following the SDK's
  guidance. Restoring the snapshot discards every write since it was taken, not
  just the migration.
- **Relay control plane.** Restore its snapshot, or use `relay migrate down`
  when the target version has a tested down migration. `relay migrate force`
  clears a dirty state; it is not a routine rollback.
- **Direct mutations.** Cancel, resume, fork, rewind, delete, and recovery that
  Relay already performed stay in the application database. Removing the
  data-plane entry does not undo them.
- **Control plane.** Relay cannot re-enable the proprietary enterprise
  connector. Restore the prior control plane and its configuration, or accept
  a control gap while the application keeps executing.

## Evidence today

Relay's live cross-language Direct cells run at 142: Python `3.8.0` and
TypeScript `v5.8` against PostgreSQL, and Python against SQLite. Unit
schema-guard tests exercise synthetic versions below, at, and above the
boundary plus an unknown version.

Migration-path fixtures now cover the SQLite cohorts at 123, 125, and the
`v1.10.0` schema-130 cohort. They prove that a database at one of those
generations is refused with the actionable diagnostic, upgraded with the SDK's
system schema migration command (`dbos.Migrate` in the Go SDK) to 142, and then
served a workflow list read. The schema-130 fixture records SQLite migration
129 because migration 130 is PostgreSQL-only (the `send_message` function and
its `search_path`). They are SQLite fixtures only: PostgreSQL migration-path
fixtures are not added, and the live PostgreSQL and SQLite cells remain at 142.
They do not mean Relay runs those generations. There is still no
per-generation runtime, and a successful upgrade is not evidence that Relay
claims those generations at runtime. [ADR
0017](../adr/0017-direct-schema-generation-policy.md) records the same limits.

## Related

- [Migrating from Conductor](from-conductor.md) for the cutover from another
  control plane.
- [Operations and migrations](operations.md) for Relay's own schema upgrades.
- [Doctor preflight](doctor.md) for the check reference.
- [Rollback procedures](rollback.md) for the tested rollback output.
