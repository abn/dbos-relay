---
type: Reference
title: Unsupported surfaces
description: What Relay does not implement, how missing routes respond, and which operations need a live executor.
order: 16
status: draft
---

# Unsupported surfaces

Relay implements the documented part of the Conductor HTTP API and a small set
of extensions. It is not a complete Conductor or DBOS Cloud replacement. This
page records the boundaries so a missing feature is a known gap rather than a
surprise.

There are three different cases, and they do not share an error:

1. The API route does not exist.
2. The route exists, but the operation has no Direct mode database path and
   needs a live executor.
3. The surface is an enterprise or closed feature that Relay does not implement
   at all.

## Missing API routes

Relay serves the operations in the vendored OpenAPI document plus its
extensions; the inventory is in [REST surface](../discovery/rest-surface.md).
A request to an API path that has no route gets HTTP 404. A registered path
with an unsupported method gets HTTP 405. These are generic router responses,
not a feature-specific error, so a 404 means Relay has no route for that path.

The vendored document was fetched from
`https://cloud.dbos.dev/conductor/v2/openapi.json` on 2026-10-11
(`api/spec/PROVENANCE.md`). It contains no path for archive, saved views,
workspaces, entitlements, organisation limits, sharding, or auto-upgrade.

Non-API paths without a file extension fall back to the dashboard's single-page
application and return HTML, not an API error. Use an API path when testing
whether an operation exists.

## Operations that need a live executor

These operations have no Direct mode database path. In read-write Direct mode
without a live executor, Relay returns HTTP 503 Service Unavailable with the
reason; import is additionally rejected with HTTP 403 in read-only mode. A
post-split Direct deployment has no executor connector, so the no-executor
state is normal there.

The reasons follow the Go SDK `Client` interface, which exposes `GetEvent`,
`ReadStream`, and `ReadStreamAsync` but no event, notification, or stream
listing and no export or import operation (`dbos-inc/dbos-transact-golang`, tag
`v1.11.0`, commit `a3d4f8cbcf05`, `dbos/dbos.go`).

| Operation | Direct mode without an executor | Reason |
| --- | --- | --- |
| Workflow event listing | 503 | The client reads events by key and has no listing operation. |
| Workflow notification listing | 503 | The client has no notification listing operation. |
| Workflow stream listing | 503 | The client reads streams by key and has no stream listing operation. |
| Workflow export | 503 | The serialized workflow format belongs to the executor, and the client has no export operation. |
| Workflow import | 403 read-only, 503 read-write without an executor | No Direct database path; the read-write gate applies first. |

Import is a mutation, so the order matters. In read-only Direct mode it is
rejected with HTTP 403 Forbidden by the read-write gate before Relay reaches the
unsupported-operation path. In read-write Direct mode the Go client has no
import operation, so Relay falls through to a live executor: a read-write
connection may serve it from a connected executor, and without one Relay
returns HTTP 503.

A single workflow event can still be read by key through Relay's event lookup
extension. Enqueue and send are Relay extensions that write portable JSON
through the Direct data plane. Set event is application-owned. The full
behaviour, including read-only and Attached mode responses, is in
[Direct mode](direct.md).

## Enterprise and closed surfaces

These surfaces are not part of Relay's API. No route-specific status is
promised for them; a path that does not exist gets the generic 404 from above.

| Surface | Relay behaviour |
| --- | --- |
| Archive endpoints | No archive API. In Direct mode, explicit delete and row-deleting retention are refused by default with HTTP 409 Conflict unless the `data_plane` entry sets `allow_unverified_delete: true`; export needs a live executor. See [Workflow retention](retention.md). Keep history with database backups or an executor-mediated export. |
| Metrics history and live metrics | Relay serves the metrics operations in its REST surface: workflow and step counts over a requested window, and the `/v1/metrics` endpoint. There is no metrics history store and no live CPU, memory, or in-flight executor telemetry. The probe reports executor liveness for recovery, not resource usage; use the application's own telemetry (for example OpenTelemetry) or Attached mode for CPU, memory, and in-flight executor telemetry. |
| Saved views | No saved views. Workflow searches are request parameters; there is no persisted view object in the API or the dashboard. |
| Organisation limits | No quota or limit API. Organisations, roles, and permissions exist, but per-organisation resource limits are not configurable. See [Authorization](../discovery/authz.md). |
| Entitlements | No entitlement surface is implemented or documented, and Relay has no licence or entitlement configuration. |
| Workspaces | No workspace object. Relay's tenancy model is organisations with roles and permissions; a workspace layer is not modelled. See [Authorization](../discovery/authz.md). |
| Client through Conductor | An SDK's external client can be configured to reach an application through a Conductor server (`ConductorAPIKey` with `ConductorURL`), which needs the enterprise module (`dbos-inc/dbos-transact-golang`, tag `v1.11.0`, commit `a3d4f8cbcf05`, `dbos/dbos.go`). Relay does not provide or proxy that path. API clients use Relay's HTTP API, and Direct mode uses the system database through the Go client. |
| Sharding runtime | No sharded execution runtime and no shard-key configuration. The SDK's sharding is a Transact Enterprise feature (`Config.Sharding`, `ClientConfig.Sharding`; `dbos-inc/dbos-transact-golang`, tag `v1.11.0`, commit `a3d4f8cbcf05`, `dbos/dbos.go`), and Relay's client configuration does not enable it (`internal/dataplane/client.go`). Relay scales with multiple instances sharing one control-plane database, with peer forwarding between them, and Direct mode keeps a client pool per application entry. See [Operations and migrations](operations.md). |
| Auto-upgrade | The SDK's auto-upgrade of workflows to the latest application version is a Transact Enterprise application feature (`Config.AutoUpgrade` and `WithAutoUpgrade`; `dbos-inc/dbos-transact-golang`, tag `v1.11.0`, commit `a3d4f8cbcf05`, `dbos/dbos.go` and `dbos/workflow.go`). Relay has no auto-upgrade control for applications, and Relay does not upgrade itself. Relay upgrades are operator-run; see [Operations and migrations](operations.md). |

## Proprietary server and connector

The proprietary Conductor server and the enterprise connector are never
inspected, run, or tested. Relay cannot re-enable the enterprise connector, and
it makes no compatibility claim about a post-split SDK in Attached mode. See
[Goals and non-goals](../design/goals.md),
[ADR 0014](../adr/0014-connector-optional-positioning.md),
[ADR 0015](../adr/0015-direct-mode-system-database.md), and
[Migrating from Conductor](from-conductor.md).

## Reporting a gap

If an operation you depend on is missing, open an issue in the public
repository with the operation name and, where possible, the public
specification pointer. Do not assume a status code or a compatibility promise
for a surface Relay has not implemented.
