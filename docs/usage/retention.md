---
type: Guide
title: Workflow retention
description: Configuring workflow history retention and global timeouts.
order: 7
status: draft
---

# Workflow retention

Retention controls how long completed workflow history is kept in an
application's system database. Relay stores each application's thresholds
and dispatches them to a healthy executor, which enforces them against its
own system database. In Direct mode Relay enforces them itself through the
official SDK client against the application system database; it never issues
raw SQL or DDL.

## Configuring thresholds

Set thresholds with `PATCH /v2/orgs/{orgName}/apps/{appName}` or
`dbosctl app update`:

* `--gc-rows-threshold`: keep history for the N most recently completed
  workflows; older completed workflows are garbage-collected.
* `--gc-time-threshold-ms`: delete history of workflows completed more
  than this many milliseconds ago.
* `--global-timeout-ms`: cancel any workflow still incomplete this many
  milliseconds after it was created.

Only completed workflows (`SUCCESS`, `ERROR`, `CANCELLED`,
`MAX_RECOVERY_ATTEMPTS_EXCEEDED`) are ever deleted. Running, enqueued, delayed,
and suspended workflows are never deleted. The global-timeout sweep cancels
workflows in `PENDING`, `ENQUEUED`, `DELAYED`, and `SUSPENDED` status that were
created before the cutoff. Deleting a workflow's history also
deletes its steps, inputs, outputs, messages, events, and streams.

## Value bounds

The server rejects nonsense thresholds with `400 Bad Request` (and
records a failure audit entry):

* Retention rows, retention time, and global timeout must not be
  negative. Zero is allowed and means keep nothing: a zero time
  threshold dispatches a cutoff of now, deleting all completed history.
* The executor timeout must be positive. The server rejects zero and
  negative values explicitly instead of silently falling back to the
  default on read.

The dashboard enforces the same bounds client-side before sending
(executor timeout minimum 1); the server rejects the rest with a failure
entry.

## Shared system databases

When multiple applications share one system database, retention applies to
the whole database: the most restrictive policy among the sharing
applications wins for every application on it. Configure identical
retention policies for all applications sharing a database
([upstream retention docs](https://docs.dbos.dev/production/retention),
confirmed 2026-09-21).
The global timeout applies only to workflows owned by the application it
is configured on.

## Archiving and external storage

Retention and delete are not archive-aware. The public Go client exposes no
`archive_pending` state and no external-object ownership, so Relay cannot tell
whether history is waiting to be archived or owns objects in an external store.
By default, explicit delete and any retention request with a time cutoff or
rows threshold is refused with HTTP 409 Conflict. Set
`allow_unverified_delete: true` on the `data_plane` entry only after verifying
the application has no `archive_pending` rows and no external objects. A
retention request that only sets a global timeout cancels work and deletes
nothing, so it needs no opt-in.

The v1.11 delete removes workflow and payload rows regardless of archive state
and does not touch `external_objects` or external stores. Relay cannot inspect
or clean external objects; verify the application's archive and external-store
cleanup. A sharded PostgreSQL system database is refused at client
initialization. SQLite has no sharded-schema startup check, and Relay claims no
sharded SQLite detection.

Source: `dbos-inc/dbos-transact-golang` v1.11.0, commit
`a3d4f8cbcf057b0bc3171aa51539725c8bdc0583`,
`dbos/internal/sysdb/system_database.go` (`DeleteWorkflows`),
`dbos/internal/sysdb/migrations/131_create_external_objects.sql`, and
`134_add_workflow_status_archive_pending.sql`; confirmed 2026-12-16.

## Dashboard status

Retention is managed through the API, `dbosctl`, and the dashboard
Settings view (per-application retention rows and hours, global timeout,
executor timeout, and private mode). The Settings form sends only filled
fields; blank fields leave current values unchanged.

## Verification status

Threshold storage and executor dispatch are covered by unit tests. Live
enforcement runs inside the SDKs; end-to-end certification with real SDK
executors is tracked under `make verify-sdk` and `make verify-live`
(see [Conformance testing](conformance.md)).

Direct mode enforces a schema guard: retention mutations are rejected with
HTTP 409 Conflict when the application system database schema is newer than
the tested window (142) or its version cannot be confirmed. The guard
applies to the retention endpoint because retention is a write operation. A
refused retention update leaves the stored application settings unchanged and
records a failure audit entry. Liveness recovery also fails closed for
unsupported schemas and does not fall back to executor recovery.
