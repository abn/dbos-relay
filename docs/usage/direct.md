---
type: Guide
title: Direct mode
description: Run Relay against the application system database with no Conductor connector.
order: 3
status: stable
---

# Direct mode

Direct mode lets Relay observe and control a DBOS Transact application through
the application's own system database. It uses the official MIT Go client, so
it works with SDK releases that no longer ship the Conductor connector. The
application needs no code change for core operation and no enterprise package.
Payload portability and the liveness signal may require configuration or
deployment changes.

Direct mode is one of three integration modes. `hybrid` keeps the executor
first and falls back to the database. `attached` uses the executor only and
ignores the database. The mode is configured per application in the declarative
manifest.

## Requirements

- A supported system database schema. This release's Direct engine requires
  the current generation, schema 142 (Go `v1.11.0`, Python `3.8.0`, TypeScript
  `v5.8`). A schema below 142 is refused at client initialization with a
  diagnostic naming the detected and required versions; the data plane is then
  unavailable, so HTTP operations return the unavailable path (typically 503
  Service Unavailable), not a schema-guard conflict. Applications at schema 123
  through 125 stay on the previous Relay release line during a bounded
  transition while they upgrade their application schema with their DBOS SDK's
  system schema migration command.
  That line remains the legacy path for at least six months after this release
  ships; the exact sunset date is in the release notes, and it receives fixes,
  not features. Schema 130 and intermediate generations are migration targets
  on the same upgrade path. Schemas newer than 142 are tolerated for reads, but
  Direct mutations fail closed with HTTP 409 Conflict until Relay supports that
  generation. See [Operations and migrations](operations.md) for the upgrade
  steps.
- A supported application system database. PostgreSQL and SQLite are supported
  and tested. SQLite-compatible engines such as Turso use the client's SQLite
  driver and are compatible but not covered by Relay's tests; verify the target
  engine before production use.
- A database URL for the application system database, supplied through an
  environment variable or a secret file. Relay never stores the URL in its own
  database.
- The manifest application name must match the DBOS application name
  (`app_name`). Relay scopes the client to that name, so a mismatch hides the
  application's rows from Direct mode.
- Read-only access by default. Enable read-write only when the operator needs
  lifecycle mutations, schedule changes, enqueue, send, workflow attribute
  updates, bulk rewind, retention execution, or recovery.
- For automatic recovery, a liveness signal from `relay probe`. An
  operator-provided signal is planned but has no published contract yet; do not
  plan on it. Without a signal, Direct mode observes and controls but does not
  detect a dead executor.

## Configuration

```yaml
version: "1"
organisation: "production"

applications:
  - name: "order-service"

data_plane:
  order-service:
    connection_string_from:
      env: "ORDER_SERVICE_DB_URL"
    integration: "direct"
    mode: "read-write"
    statement_timeout_secs: 10
    max_connections: 5
    # allow_unverified_delete: true  # only after verifying no archive/external use
```

`relay apply -f relay.yaml --database-url "$RELAY_DATABASE_URL"` provisions
control-plane records such as the organisation, applications, alert rules, and
API keys, but it does not register the data-plane connection. Start or restart
Relay with `RELAY_CONFIG` pointing at the manifest. The server applies the
manifest and registers each non-Attached data plane at startup; schema
verification happens when the client is created. If initialization fails,
Relay logs `failed eager data-plane client initialization`, keeps the
application configured, and retries after a short backoff with
`failed lazy data-plane client initialization`. Once initialized, Relay routes
requests for `order-service` to the database first. A live executor is used for
operations the database path does not support.

## Liveness probe

`relay probe` is a single static binary. Run it beside the application process,
sharing the process lifetime, and pass the same executor identity the SDK uses.
It sends a heartbeat every ten seconds. A missed heartbeat expires after the
configured TTL and starts the executor grace period, after which Relay
re-enqueues the dead executor's pending workflows through the system database.
The probe endpoint requires `RELAY_INTERNAL_SECRET`; Relay does not mount it
when the secret is unset.

```bash
export DBOS_APP_NAME="order-service"
export DBOS__VMID="order-service-0"
export DBOS__APPVERSION="v1.2.0"
export RELAY_INTERNAL_SECRET="..."

relay probe --relay-url "http://relay.internal:8090" --org production --app "$DBOS_APP_NAME"
```

On graceful shutdown the probe sends a stop heartbeat. If the process is
killed, the heartbeat expires and Relay starts the grace period.

The probe is the supported liveness path today. A Kubernetes operator that
supplies the same signal from pod lifecycle events is planned but has no
published contract yet; do not design a migration around it.

## Supported operations

Direct mode serves the following operations from the application system
database. Relay extension endpoints add enqueue and send with DBOS portable
JSON, keyed event lookup, workflow attribute updates, and bulk rewind; they are
not part of the vendored Conductor OpenAPI.

| Operation | Database path |
| --- | --- |
| Workflow queries, steps, aggregates | Official client reads |
| Cancel, resume, fork, rewind, delete | Official client mutations |
| Schedules, queues, application versions, recovery | Official client operations |
| Enqueue and send | Official client writes with DBOS portable JSON |
| Workflow event lookup by key | Official client reads by key |
| Workflow attributes and bulk rewind | Official client mutations; both extensions require read-write mode |
| Metrics | Workflow and step counts grouped by name over the requested window |
| Retention execution | Deletes terminal workflow history in batches and cancels work that outlived the global timeout |

Resume accepts an optional `queueName` and `queuePartitionKey`.
`queuePartitionKey` is a Relay extension to the wire message; the public Go
`v1.11.0` client API behind it is `WithResumeQueuePartitionKey`
(`dbos/workflow.go`), alongside `WithResumeQueue`. Direct mode passes both to
the client. When a field is absent the workflow keeps its own queue and
partition key: `queueName` alone overrides the queue, `queuePartitionKey`
alone overrides the partition, and neither leaves both unchanged. An Attached
executor that does not know `queue_partition_key` may reject or ignore it; a
decoder that ignores unknown JSON members, as the current Go SDK's does,
drops it, and whether `queue_name` is honored then depends on its decoder and
contract.

Workflow and schedule reads report durable-object identity (`objectName`,
`objectId`) when the public client exposes it, and a schedule's `queueName`
and `queuePartitionKey`. These REST properties are omitted when absent.
`ShardKey` is never reported because sharding stays fail-closed. An older
Attached executor may omit these fields.

Metrics use `workflow_status` creation times for workflow counts and
`operation_outputs` completion times for step counts, matching the public Python
and TypeScript SDK implementations. They report counts, not live CPU, memory, or
in-flight executor telemetry; use a probe, OpenTelemetry, or Attached mode for
that.

Retention follows the documented DBOS policy. It deletes only `SUCCESS`,
`ERROR`, `CANCELLED`, and `MAX_RECOVERY_ATTEMPTS_EXCEEDED` workflows, leaves
running, enqueued, delayed, and suspended work alone, and resolves the more
restrictive of the time and rows thresholds. The global-timeout sweep cancels
workflows in `PENDING`, `ENQUEUED`, `DELAYED`, and `SUSPENDED` status that were
created before the cutoff. The rows threshold counts the configured
application's workflows because Direct mode scopes the client to that
application; a system database shared by several applications needs the same
policy on each entry. Retention requires `mode: read-write`.

The following operations have no database path because the MIT Go client has no
operation that can serve them:

| Operation | Direct mode |
| --- | --- |
| Workflow event, notification, and stream listings | Executor only. The client reads events and streams by key, not by listing, and Relay does not read the system tables directly. A single event can be read by key through the Relay extension below. |
| Export | Executor only. The serialized workflow format belongs to the executor and is SDK-specific. |
| Import | Executor only. The Go client has no import operation. A read-only Direct connection rejects it at the read-only gate with `403 Forbidden`; a read-write Direct connection falls through to a live executor and returns `503 Service Unavailable` with the reason when none is connected. |

Event, notification, and stream listings, export, and import fall through to a
live executor in Direct mode and return `503 Service Unavailable` with the
reason when none is connected. Import is a mutation, so a read-only Direct
connection rejects it with `403 Forbidden` before an executor is considered;
a read-write connection may serve it from a connected executor. Relay does not
retry a mutation against an executor after a database failure.

Every operation uses the official Go client; Relay does not issue raw SQL
against `dbos.*` tables.

## Sharding

Relay never enables the SDK's sharding mode and never binds shard keys. On
PostgreSQL, the Go client checks `information_schema` at startup and refuses a
schema whose `workflow_status` has a `shard_key` column when sharding is not
enabled, so a sharded PostgreSQL database cannot connect; `relay doctor`
reports it as a configuration failure. SQLite has no sharded-schema startup
check because sharding is a PostgreSQL feature, so Relay makes no claim that
it can detect a sharded SQLite database. With sharding disabled the public
client does not load shard keys into workflow read results, so one cannot
appear on a current read. If a future client version returns one, Direct mode
refuses it instead of dropping it, and the client refuses further database
operations until Relay restarts. The REST surface maps the refusal to HTTP
409 Conflict rather than a generic 503.

Source: `dbos-inc/dbos-transact-golang` v1.11.0, commit
`a3d4f8cbcf057b0bc3171aa51539725c8bdc0583`,
`dbos/internal/sysdb/sharding.go` (`holdsShardedSchema`,
`shardedSchemaError`) and its startup call in
`dbos/internal/sysdb/system_database.go`; confirmed 2026-12-16.

`dbos.NewClient` also reads `DBOS__CLOUD` and `DBOS__CONDUCTOR_*` environment
variables even when the Conductor configuration fields Relay passes are empty.
Relay does not intend to use Conductor in Direct mode; do not set those
variables in Relay's environment.

## Archiving and external storage

`archive_pending` and external-object ownership are not exposed by the public
client. Relay cannot see whether a workflow is pending archive or owns
external objects, so explicit delete and row-deleting retention are refused by
default with HTTP 409 Conflict. Set `allow_unverified_delete: true` on the
`data_plane` entry only after verifying the application has no
`archive_pending` rows and no external objects. The flag and the retention
boundary are documented in [Workflow retention](retention.md).

The v1.11 delete removes workflow and payload rows regardless of
`archive_pending` and does not touch `external_objects` or external stores.
Relay cannot inspect or clean external objects; the operator must verify the
application's archive and external-store cleanup. Relay claims no runtime
support for sharding, archiving, or external storage.

Source: `dbos-inc/dbos-transact-golang` v1.11.0, commit
`a3d4f8cbcf057b0bc3171aa51539725c8bdc0583`,
`dbos/internal/sysdb/system_database.go` (`payloadTables`, `DeleteWorkflows`,
`deleteWorkflowIDs`),
`dbos/internal/sysdb/migrations/131_create_external_objects.sql`, and
`134_add_workflow_status_archive_pending.sql`; confirmed 2026-12-16.

Payloads are read in their stored format, including DBOS portable JSON. Python
and TypeScript default to native serializers; configure the portable JSON
serializer when payloads need to be readable across languages. In Python use
`DBOSPortableJSONSerializer`; in TypeScript use a serializer whose `name()` is
`portable_json`. The cross-language fixtures in `tests/direct` are a worked
example. Values Relay cannot decode are displayed as opaque and are not written
back.

## Relay extension endpoints

Enqueue, send, keyed event lookup, workflow attribute updates, and bulk rewind
are Relay extensions. The vendored Conductor OpenAPI defines no operation for
them, so Relay adds routes of its own rather than presenting them as Conductor
contract operations. They use the same authentication, application scoping,
read-write gate, and problem-details errors as the rest of the API.

`POST /v2/orgs/{orgName}/apps/{appName}/workflows/enqueue` writes a workflow
row to the application system database and returns `201 Created` with the new
workflow ID and a `Location` header:

```json
{
  "workflowName": "orders",
  "queueName": "orders-q",
  "payload": {"order": 42},
  "workflowId": "optional-caller-supplied-id",
  "appVersion": "optional-version",
  "queuePartitionKey": "optional-partition"
}
```

```json
{"workflowId": "5c6f0d9e-..."}
```

`POST /v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/send` writes a
message row for the destination workflow and returns `204 No Content`:

```json
{
  "topic": "orders",
  "payload": {"status": "ready"},
  "idempotencyKey": "optional-key"
}
```

The payload is any JSON value. Relay stores it with the DBOS portable JSON
serializer, so an executor in another language can decode it. A payload that is
missing or not valid JSON is rejected with `400 Bad Request`; Relay does not
re-encode an opaque value.

`GET /v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/event?key={key}`
reads one event value for the target workflow through the official client's
keyed event operation:

```json
{"key": "orders", "value": {"status": "ready"}}
```

`value` is the decoded value stored under the key. Portable JSON is readable
across languages. A key Relay cannot find returns `404 Not Found`, and an empty
or missing `key` returns `400 Bad Request`. A stored value in a serializer the
client cannot decode returns `503 Service Unavailable`. The lookup is a read,
so a read-only Direct connection serves it.

`PUT /v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/attributes`
updates one workflow's custom attributes and returns `204 No Content`:

```json
{
  "attributes": {"team": "payments", "tier": 2},
  "merge": false
}
```

`attributes` is a JSON object or `null`. By default the object replaces the
stored attributes, and `null` or an empty object clears them. With
`"merge": true` Relay shallow-merges the top-level keys instead: matching keys
are overwritten, other keys are kept, and a `null` value is stored as JSON
null. A merge with `null` or missing `attributes` is rejected with
`400 Bad Request`, as are an empty body, unknown fields, malformed JSON, and
attributes that are not an object.

`POST /v2/orgs/{orgName}/apps/{appName}/workflows/bulk-rewind` rewinds a batch
of workflows and returns `204 No Content`:

```json
{
  "workflowIds": ["wf-1", "wf-2"],
  "startStep": 0,
  "appVersion": "v2",
  "queueName": "orders-q",
  "queuePartitionKey": "tenant-a"
}
```

`workflowIds` is required and must be non-empty, unique, and free of blank IDs.
`startStep` is an optional non-negative integer that defaults to `0` and applies
to every workflow in the batch. `appVersion`, `queueName`, and
`queuePartitionKey` are optional; an absent value keeps each workflow's stored
version, queue, or partition key. All fields are validated before any workflow
changes, and the batch is all or nothing: a missing or active workflow refuses
the whole batch. Only terminal workflows can be rewound, so cancel an active one
first. A batch rewind is not a delete, so `allow_unverified_delete` does not
apply to it.

The attribute update is grounded in the public MIT Go client
`dbos.SetWorkflowAttributes` with `dbos.WithMergeAttributes` (`dbos/workflow.go`).
Bulk rewind uses the client's exported internals seam,
`internals.Runtime.RewindWorkflows(internals.RewindWorkflowsInput)`
(`dbos/internals/internals.go`), backed by
`dbos/internal/sysdb/system_database.go` `RewindWorkflows`.

Source: `dbos-inc/dbos-transact-golang`, tag `v1.11.0`, commit
`a3d4f8cbcf057b0bc3171aa51539725c8bdc0583`, confirmed 2026-12-16.

The routes follow the application integration mode. Direct and Hybrid use the
database. Attached refuses with `501 Not Implemented`. A read-only Direct
connection fails closed for enqueue, send, attribute updates, and bulk rewind
with `403 Forbidden`, and Relay does not retry the write over an executor
socket. A missing data-plane connection also returns `501`.

Both extension writes are audited: attribute updates record the `workflow`
target, and bulk rewind records the operation with the batch's workflow IDs.
Invalid or malformed requests also record a failure entry. Validation failures
return `400 Bad Request`. A workflow that does not exist returns `404 Not Found`.
A workflow whose state refuses the change returns `409 Conflict`, as do a
schema outside the supported window and a sharded database. An unreachable data
plane returns `503 Service Unavailable`.

Attribute updates honor the Go context deadline, so Relay's data-plane
statement timeout maps to `504 Gateway Timeout` for them. The SDK runs bulk
rewind on an uncancellable context (`dbos/enterprise.go:342-343`; `WithoutCancel`
is defined in `dbos/dbos.go`), so request cancellation or Relay's context
deadline does not interrupt an in-flight bulk rewind and Relay does not
guarantee a context-timeout `504` for it. The `statement_timeout_secs` value is
also injected into the PostgreSQL connection URL, so PostgreSQL's server-side
`statement_timeout` can still abort a rewind statement; that database error
takes the default write error path and returns `503 Service Unavailable`, not
`504`.

Set event is application-owned. The MIT Go client exposes `SetEvent` only to a
running workflow, and the exported `dbos/internals` seam does not export the
input type its `SystemDatabase.SetEvent` requires. Relay does not reflect into
the client or write the event table directly, so there is no operator set-event
action. A workflow that needs an operator to unblock it should use Send and
Recv: the operator sends a message from the console or the send endpoint, and
the workflow waits on `Recv` for that topic. This is the recommended pattern for
new workflows because it works in Direct mode and has a documented operator
path. An existing workflow that already depends on set-event needs an
application change to that pattern before Direct mode can unblock it.

## Security

Direct mode needs database credentials. Treat them as operator secrets:

- pass them through `connection_string_from` or `${ENV_VAR}` expansion, never
  in the committed manifest;
- grant a least-privilege role: read-only for observation, a separate
  read-write role only where mutations are required;
- restrict the Relay host's network path to the database;
- keep `RELAY_INTERNAL_SECRET` set and protect the probe endpoint.

Relay does not run migrations, DDL, or arbitrary queries against the
application database, and it adds no Relay-owned tables, columns, indexes,
triggers, functions, or configuration to it. Removing Relay leaves the DBOS
application database valid and compatible with Conductor. The SDK client
verifies the schema at startup with migrations skipped, and Relay captures the
version from the client's diagnostic log. A read-only connection fails closed;
Relay does not retry a mutation over an executor socket to bypass it. A schema
newer than the supported generation (142) also fails closed for mutations: the
client tolerates the schema for reads, but Relay rejects cancel, resume, fork,
rewind, delete, schedule changes, enqueue, send, attribute updates, bulk
rewind, latest-version changes, and retention with HTTP 409 Conflict. The
retention and latest-version handlers propagate the refusal and do not persist
control-plane settings. Liveness
recovery also fails closed for unsupported schemas and does not fall back to
executor recovery. The probe endpoint is accepted only for applications
configured with `integration: direct`.

The schema version is captured when the SDK client connects. If the application
system database is upgraded, Relay must be restarted to re-capture the version;
the running process cannot detect the change.

## When to use Attached mode instead

Use Attached mode for applications on SDK releases that still contain the
public connector, for Java `1.2.0` and below (schema 114 in `1.2.0`), and when
live executor telemetry is required. The two modes can run side by side; the
manifest chooses per application.
