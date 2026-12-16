---
type: Guide
title: Payload portability
description: How workflow payloads are stored, what Relay can read across SDKs, and where external objects and archives sit.
order: 15
status: draft
---

# Payload portability

DBOS Transact stores workflow state, including inputs, outputs, errors, events,
messages, and stream entries, in the application system database, with workflow
inputs and outputs in the out-of-line payload tables recorded in
[ADR 0013](../adr/0013-out-of-line-workflow-payloads.md). Relay reads that state
through the official MIT Go client and treats a payload as bytes. It does not
translate a value into another language's format, and it never writes back a
value it could not decode.

## Stored formats

Each SDK writes with its own serializer by default. At the supported releases:

- Python `3.8.0` uses `py_pickle`, which base64-encodes `pickle.dumps`
  (`dbos-inc/dbos-transact-py`, tag `3.8.0`, commit `d4418f43ce30`,
  `dbos/_serialization.py`, fetched 2026-12-16).
- TypeScript `v5.8` uses `js_superjson`, built on superjson
  (`dbos-inc/dbos-transact-ts`, tag `v5.8`, commit `fd0ab21592c4`,
  `src/serialization.ts`, fetched 2026-12-16).
- Go `v1.11.0` uses `DBOS_JSON` by default, with an optional gob serializer from
  `NewGobSerializer` (`dbos-inc/dbos-transact-golang`, tag `v1.11.0`, commit
  `a3d4f8cbcf05`, `dbos/serialization.go`).

DBOS portable JSON is the cross-language format; the Go SDK describes
`portable_json` as the format for cross-language interop
(`dbos/serialization.go`). Each SDK names it `portable_json`:

- Python: `DBOSPortableJSONSerializer` (`dbos/_serialization.py`).
- TypeScript: `DBOSPortableJSON` (`src/serialization.ts`).
- Go: `PortableSerializerName`, with `PortableWorkflowArgs` for workflow
  inputs (`dbos/serialization.go`).

Relay's enqueue and send extensions write DBOS portable JSON, and the
cross-language fixtures in the Direct test suite use the portable serializer,
which is why the Go client can read them. See [Direct mode](direct.md) and
[Multi-SDK verification](../testing/verify-sdk.md).

## What Relay can and cannot do

Relay can read values the Go client can decode, display them, and serve them
through the HTTP API. It cannot:

- decode a Python `py_pickle` or a TypeScript `js_superjson` value, because the
  Go client has no matching serializer;
- re-encode a payload into another serializer;
- unpickle untrusted data, or write back an opaque value.

The last two limits are recorded in
[ADR 0015](../adr/0015-direct-mode-system-database.md). A value Relay cannot
decode is displayed as opaque, with its raw form kept intact. This is a display
and read limitation, not data loss: the stored bytes are unchanged.

Changing an application's serializer affects new writes only. Workflows that
are already in flight keep the bytes their SDK wrote. Do not switch serializers
under in-flight workflows without a staging test; either drain them first or
keep a reader that understands both formats. Portable JSON is the recommended
target because the Python, TypeScript, and Go SDKs can read it and Relay's
extensions write it.

## External objects

DBOS Transact Enterprise can store large values in an external object store and
keep only a reference in the system database. The Go SDK exposes
`StoreExternalObject` and `LoadExternalObject`, and marks `ExternalStores` as a
Transact Enterprise feature (`dbos-inc/dbos-transact-golang`, tag `v1.11.0`,
commit `a3d4f8cbcf05`, `dbos/dbos.go` and `dbos/enterprise.go`). Relay's client
configuration sets only the database URL, application name, logger, and startup
timeout (`internal/dataplane/client.go`), so no external store is configured
and Relay cannot fetch those objects. A payload that references one is outside
Relay's portability boundary.

If an application uses external objects:

- back up and retain the object store separately from the system database;
- treat the object store's lifecycle as the application owner's responsibility;
- use the application's own store tooling to inspect or move objects, because
  Relay cannot resolve an external reference or display the object's contents.

The schema policy in [ADR 0017](../adr/0017-direct-schema-generation-policy.md)
covers the system database. It says nothing about objects held elsewhere.

## Archiving and retention

Relay has no archive API. In Direct mode, explicit delete and retention
requests with a time cutoff or rows threshold are refused by default with HTTP
409 Conflict unless the `data_plane` entry sets `allow_unverified_delete: true`;
retention also needs `mode: read-write`. A retention request that only sets a
global timeout cancels work but deletes nothing, so it needs no opt-in. See
[Workflow retention](retention.md). Export and import have no Direct database
path; [Unsupported surfaces](unsupported.md) records the read-only gate and
executor behaviour. If history must be kept, take a database backup or export
it while an executor is available before retention removes it.

Application-level archiving is outside Relay's scope. Relay adds no objects to
the application database, so an archive written by the application or its SDK
remains the application's to manage.

## Migration ordering

When moving an application between control planes or schema generations:

1. Snapshot the application system database, and the external object store if
   one is used. Snapshot Relay's control-plane database too if Relay is already
   deployed.
2. Upgrade the application's system database with its DBOS SDK's system schema
   migration command if it is below the current generation. Relay never does
   this.
3. Upgrade Relay, then verify with `relay doctor` and one workflow read.
4. Test payload reads and one safe mutation in staging before production. If
   the serializer changed, confirm that both old and new payloads are readable.
5. Keep the rollback path from [Rollback procedures](rollback.md) ready. A
   restored application snapshot discards every write since the snapshot, not
   only Relay's changes.

Related: [Direct mode](direct.md), [Migrating from Conductor](from-conductor.md),
[Operations and migrations](operations.md), and
[ADR 0013](../adr/0013-out-of-line-workflow-payloads.md) for the out-of-line
payload history.
