---
type: Reference
title: Relay API contract
description: What Relay owns in its API, the frozen Conductor compatibility subset, and the documented extensions and divergences.
order: 4
status: draft
---

# Relay API contract

Relay's own API is authoritative for Relay's behaviour ([ADR
0016](../adr/0016-relay-owned-api-contract.md)). The code, its tests, and this
documentation define what Relay serves. Conductor HTTP and executor WebSocket
compatibility is a bounded layer for supported Attached SDKs and existing
clients such as `dbosctl`, not a parity checklist. Upstream releases are
capability inputs, evaluated within Relay's primitives and recorded as adopted,
adapted, declined, or a gap.

This page is the reference for that boundary. It does not repeat the support,
access, or portability pages; it links them.

## Sources of truth

- Relay's HTTP routes, request and response types, error model, and tests in
  the repository.
- The served OpenAPI documents at `/openapi.json`, `/openapi-3.0.json`, and
  `/openapi.yaml`, which currently derive from the vendored Conductor document.
- The [REST surface inventory](../discovery/rest-surface.md) for the operation
  inventory and its provenance.
- [Executor WebSocket protocol](../protocol/executor-ws.md) and [Wire to REST
  mapping](../protocol/wire-to-rest.md) for the Attached protocol.

Capabilities and protocol details derive only from the permitted sources in
the [clean-room rules](../contribution/clean-room.md); Relay never inspects the
proprietary server, console, or connector.

The vendored document is a compatibility input. Where Relay's implementation
and the document disagree, the implementation and its tests are the contract,
and the disagreement is recorded below or in the inventory.

## Frozen compatibility subset

The subset is frozen in the sense that supported clients keep working against
it. It is not a promise that every operation in the vendored document is
implemented or maintained.

**Core Attached executor protocol.** The WebSocket handshake, executor
registration, heartbeat and liveness, recovery dispatch, and the workflow,
queue, schedule, and step messages that supported SDK executors send. The
message catalogue is in [Executor WebSocket
protocol](../protocol/executor-ws.md); the mapping to REST records is in [Wire
to REST mapping](../protocol/wire-to-rest.md).

**REST operations used by `dbosctl`.** `dbosctl` is the reference HTTP client
for the compatibility subset, and [Client
behaviour](../discovery/client-behaviour.md) maps each command to its
operation. The mapped groups are:

- identity and tokens: `GET /v2/users/me`, token list, create, rename, delete,
  and permission listing;
- applications: list, get, register, delete, update, versions, latest version,
  executors, and metrics;
- queues: list and get;
- schedules: list, get, pause, resume, trigger, and backfill;
- workflows: search, get, steps, events, cancel and bulk cancel, resume and
  bulk resume, delete and bulk delete, and fork;
- permissions: list.

The supported SDK external clients do not consume this HTTP subset in Direct
mode: they use the application system database through the SDK client. In
Attached mode the executor protocol above is the compatibility surface. The
operation table is in the [REST surface
inventory](../discovery/rest-surface.md). The vendored document defines 66
operations; the `dbosctl` set is smaller, and an operation present in the
document is not by itself a support promise.

**Other served operations.** Relay also implements Conductor operations that
`dbosctl` does not map: alerting rule list, create, and delete; autoscaling
policy get, set, and delete; autoscale recommendations by application and
version; step and workflow aggregates; workflow rewind, bulk fork-from-failure
(executor only), export, import, notification and stream listings; and the
OIDC-gated organisation, member, role, domain-claim, secret, audit-log, join,
and user registration operations. They are inventoried in the REST surface, and
the permission model is in [Authorization and key
format](../discovery/authz.md). They are not part of the frozen `dbosctl`
subset, so their compatibility is a Relay contract decision rather than an
upstream promise.

## Relay extensions

These routes are Relay-owned and are not operations in the vendored Conductor
document:

| Operation | Route | Notes |
| --- | --- | --- |
| Enqueue workflow | `POST /v2/orgs/{orgName}/apps/{appName}/workflows/enqueue` | Direct and Hybrid data plane. Writes a workflow row with DBOS portable JSON and returns `201 Created` with the workflow ID and a `Location` header. |
| Send message | `POST /v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/send` | Direct and Hybrid data plane. Writes a message row with portable JSON and returns `204 No Content`. |
| Keyed event lookup | `GET /v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/event?key=` | Direct and Hybrid data plane read. Returns the decoded value, `404` for an unknown key, and `400` for a missing key. |
| Update workflow attributes | `PUT /v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/attributes` | Direct and Hybrid data plane. Replaces the stored attributes by default, clears them with `null` or `{}`, and shallow-merges with `"merge": true`. Returns `204 No Content`; audited as `workflow.attributes`. |
| Bulk rewind workflows | `POST /v2/orgs/{orgName}/apps/{appName}/workflows/bulk-rewind` | Direct and Hybrid data plane. All-or-nothing rewind of terminal workflows, with `startStep` defaulting to `0` for every workflow and optional version, queue, and partition overrides. Returns `204 No Content`; audited as `workflow.bulk_rewind`. |

They follow the application integration mode. Direct and Hybrid use the
database; Attached returns `501 Not Implemented`. A read-only Direct connection
returns `403 Forbidden` for every extension write (enqueue, send, attribute
update, and bulk rewind), and Relay does not retry the write over an executor
socket. The schema guard and sharding refusal apply to the extension writes as
they do to other mutations. A workflow that does not exist returns `404 Not
Found`, and a workflow whose state refuses the change returns `409 Conflict`.
Bulk rewind runs on the SDK's uncancellable context
(`dbos-inc/dbos-transact-golang` v1.11.0, `dbos/enterprise.go:342-343`), so
request cancellation or Relay's context deadline does not interrupt an
in-flight rewind and no context-timeout `504` is guaranteed for it. The
PostgreSQL server-side `statement_timeout` can still abort a rewind statement,
which returns `503 Service Unavailable` through the default write error path.
Attribute updates honor the context deadline and map it to `504 Gateway
Timeout`. Set event is application-owned and has no Relay endpoint. The full
behaviour, payloads, and error cases are in [Direct mode](../usage/direct.md).

Relay also serves operational routes that are not Conductor operations:
`GET /v2/orgs`, the needs-attention summary, lifecycle event streams over
server-sent events, and the Prometheus `/v1/metrics` endpoint. They are
Relay-owned. The event stream format is in [Wire to REST
mapping](../protocol/wire-to-rest.md); the metrics endpoint and its
`metric.read` permission are in [Metrics and alerting
surface](../discovery/metrics-alerting.md) and [Authorization and key
format](../discovery/authz.md). The organisation listing and needs-attention
routes have no dedicated reference page, and no permission claim is made for
them here.

## Documented divergences

These are deliberate differences from the vendored Conductor document or from
the hosted product. Each returns a defined response rather than a silent
approximation.

| Area | Relay behaviour | Where it is documented |
| --- | --- | --- |
| Application name length | 3 to 256 characters, matching the vendored contract. The PostgreSQL check uses a character-set check plus a length range because it rejects regexp repetition counts above 255. | [REST surface inventory](../discovery/rest-surface.md) |
| Partitioned-queue autoscaling | Accepted and sized by queue-wide concurrency parameters; per-partition limits are ignored. | [Autoscaling](../usage/autoscaling.md) |
| Direct schema generation | 142 is the primary generation. A below-floor database is refused at client initialization; an initialized client on a newer or unconfirmed generation fails mutations closed with HTTP 409 Conflict. | [ADR 0017](../adr/0017-direct-schema-generation-policy.md), [Supported SDKs](../usage/supported-sdks.md) |
| Direct delete and retention | Explicit delete and row-deleting retention are refused with HTTP 409 Conflict unless the entry sets `allow_unverified_delete: true`, because archive and external-object state cannot be inspected through the public client. | [Workflow retention](../usage/retention.md) |
| Cloud and enterprise surfaces | Not implemented. Missing paths get the generic 404, and no route-specific status is promised. | [Unsupported surfaces](../usage/unsupported.md) |

## Changes and versioning

Relay's API can change for Relay users without an upstream equivalent, and
upstream changes do not automatically change Relay's contract ([ADR
0016](../adr/0016-relay-owned-api-contract.md)).

- A change that adds an extension, changes a request or response shape, or
  removes a compatibility operation states its operator problem, the Relay
  primitives it uses, and whether it changes the contract.
- Compatible additions are served alongside the existing routes. A client
  should not assume that an operation in the vendored document will be
  implemented, or that a Relay extension exists in a deployment of another
  version.
- Schema and compatibility changes are versioned with the Relay release and
  recorded in the [documentation log](../log.md) and the
  [changelog](../changelog.md).

This is not a parity checklist. An upstream operation that does not serve a
Relay capability is declined, left unsupported with a clear problem response,
or recorded as a gap.
