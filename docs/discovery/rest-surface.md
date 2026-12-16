---
type: Reference
title: REST API surface and operation inventory
description: Complete inventory of Conductor v2 REST operations, data storage tiering, schema constraints, and wire mappings.
order: 2
status: draft
---

# REST API surface and operation inventory

Relay serves the DBOS Conductor v2 HTTP REST operations as a bounded
compatibility layer for supported clients and existing tooling, alongside
Relay's own extension routes ([ADR
0016](../adr/0016-relay-owned-api-contract.md)). This document inventories every
operation defined by the vendored OpenAPI document, records where the backing
data lives (Relay control-plane store versus live dispatch to an executor over
WebSockets), identifies OIDC-gated operations in the document, documents naming
and error constraints, and catalogues schema fields that Relay does not
populate. Relay's own API contract, including the frozen compatibility subset,
its extensions, and its documented divergences, is in [Relay API
contract](../design/relay-api-contract.md).

## Specification provenance

The REST surface is described by two OpenAPI documents vendored under
`api/spec/`: `openapi.json` (OpenAPI 3.1.0) and `openapi-3.0.json` (OpenAPI
3.0.3). The base fetch URLs, fetch date, acquisition record, and SHA256
checksums are recorded in `api/spec/PROVENANCE.md`, which is the single source
of truth for them; this page does not duplicate those values.

The documents derive from the publicly served Conductor v2 specification.
Both endpoints responded with HTTP 200 OK to unauthenticated GET requests,
with no click-through licensing, which makes them a permitted public source
under the [clean-room rules](../contribution/clean-room.md). Relay may extend
the vendored documents locally with Relay-owned schema fields and additions
([ADR 0016](../adr/0016-relay-owned-api-contract.md); see also [ADR
0010](../adr/0010-openapi-redistribution.md)). Check `api/spec/PROVENANCE.md`
for the checksums that correspond to the current documents rather than relying
on a copy here. The [provenance ledger](provenance.md) records the source
register.

## Operation inventory

The OpenAPI specification defines 66 operations across applications, workflows,
steps, queues, schedules, executors, alerting rules, metrics, organizations,
members, roles, and tokens.

Per Relay architectural invariants and ADR 0004, Relay never executes direct raw
SQL against an application's system database. Workflow, step, queue, and schedule
data are fetched on demand from executors over the WebSocket connection hub, or
through the official SDK client when an application has an explicitly configured
data-plane connection. In `direct` integration the database is tried first and a
live executor serves only operations the database cannot. In `hybrid`
integration the executor is preferred, with one exception: fleet-wide aggregate
queries (`GetWorkflowAggregates`, `GetStepAggregates`) go to the database first
so heavy analytical reads do not load worker executors
(`internal/router/router.go` `Dispatch` and `isFleetAggregate`). `attached`
ignores the database (see [Data-plane
access](../architecture/dataplane.md)). System metadata (applications,
versions, API keys, alert rules, and executor registrations) is stored in
Relay's own control-plane database, PostgreSQL or embedded SQLite.

The **Storage or dispatch** column uses these shorthands. `Relay store` is
Relay's control-plane database. `Router` means Relay dispatches the request
through the router: to a live executor in Attached mode, or to the
Direct/Hybrid application database when a data-plane connection is registered
and the operation has a database path. `Executor only` means the MIT Go client
cannot serve the operation, so a live executor is required. The per-operation
Direct behaviour is in [Direct mode](../usage/direct.md).

| Method | Path | Operation ID | Storage or dispatch | OIDC Required | Wire Message |
| --- | --- | --- | --- | --- | --- |
| `GET` | `/v2/orgs/{orgName}` | `getOrg` | Relay store | Yes | N/A |
| `PATCH` | `/v2/orgs/{orgName}` | `updateOrg` | Relay store | Yes | N/A |
| `GET` | `/v2/orgs/{orgName}/apps` | `listApps` | Relay store | No | N/A |
| `DELETE` | `/v2/orgs/{orgName}/apps/{appName}` | `deleteApp` | Relay store | No | N/A |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}` | `getApp` | Relay store | No | N/A |
| `PATCH` | `/v2/orgs/{orgName}/apps/{appName}` | `updateApp` | Relay store; Router for retention | No | `RetentionRequest` (when retention fields are set) |
| `PUT` | `/v2/orgs/{orgName}/apps/{appName}` | `registerApp` | Relay store | No | N/A |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/alerting-rules` | `listAlertingRules` | Relay store | No | N/A |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/alerting-rules` | `createAlertingRule` | Relay store | No | N/A |
| `DELETE` | `/v2/orgs/{orgName}/apps/{appName}/alerting-rules/{ruleId}` | `deleteAlertingRule` | Relay store | No | N/A |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/autoscale` | `getAutoscale` | Relay store (policy) + Router (`GetQueueRequest`, `ListWorkflowsRequest`) | No | `GetQueueRequest`, `ListWorkflowsRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/autoscale/versions/{version}` | `getAutoscaleVersion` | Relay store (policy) + Router (`GetQueueRequest`, `ListWorkflowsRequest`) | No | `GetQueueRequest`, `ListWorkflowsRequest` |
| `DELETE` | `/v2/orgs/{orgName}/apps/{appName}/autoscaling-policy` | `deleteAutoscalingPolicy` | Relay store | No | N/A |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/autoscaling-policy` | `getAutoscalingPolicy` | Relay store | No | N/A |
| `PUT` | `/v2/orgs/{orgName}/apps/{appName}/autoscaling-policy` | `setAutoscalingPolicy` | Relay store, validated via Router (`GetQueueRequest`) | No | `GetQueueRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/executors` | `listExecutors` | Relay store | No | N/A |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/metrics` | `listMetrics` | Router (`GetMetricsRequest`) | No | `GetMetricsRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/queues` | `listQueues` | Router | No | `ListQueuesRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/queues/{queueName}` | `getQueue` | Router | No | `GetQueueRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/schedules` | `listSchedules` | Router | No | `ListSchedulesRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/schedules/{scheduleName}` | `getSchedule` | Router | No | `GetScheduleRequest` |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/schedules/{scheduleName}/backfill` | `backfillSchedule` | Router | No | `BackfillScheduleRequest` |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/schedules/{scheduleName}/pause` | `pauseSchedule` | Router | No | `PauseScheduleRequest` |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/schedules/{scheduleName}/resume` | `resumeSchedule` | Router | No | `ResumeScheduleRequest` |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/schedules/{scheduleName}/trigger` | `triggerSchedule` | Router | No | `TriggerScheduleRequest` |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/steps/aggregates` | `getStepAggregates` | Router | No | `GetStepAggregatesRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/versions` | `listAppVersions` | Router; Relay store fallback | No | `ListApplicationVersionsRequest` |
| `PATCH` | `/v2/orgs/{orgName}/apps/{appName}/versions/latest` | `setLatestAppVersion` | Router + Relay store | No | `SetLatestApplicationVersionRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/workflows` | `listWorkflows` | Router | No | `ListWorkflowsRequest` |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/workflows/aggregates` | `getWorkflowAggregates` | Router | No | `GetWorkflowAggregatesRequest` |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/workflows/bulk-cancel` | `bulkCancelWorkflows` | Router | No | `CancelWorkflowRequest` (bulk) |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/workflows/bulk-delete` | `bulkDeleteWorkflows` | Router | No | `DeleteWorkflowRequest` (bulk) |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/workflows/bulk-fork-from-failure` | `bulkForkWorkflowsFromFailure` | Executor only | No | `ForkFromFailureRequest` |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/workflows/bulk-resume` | `bulkResumeWorkflows` | Router | No | `ResumeWorkflowRequest` (bulk) |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/workflows/import` | `importWorkflow` | Executor only (403 in read-only Direct) | No | `ImportWorkflowRequest` |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/workflows/search` | `searchWorkflows` | Router | No | `ListWorkflowsRequest` |
| `DELETE` | `/v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}` | `deleteWorkflow` | Router | No | `DeleteWorkflowRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}` | `getWorkflow` | Router | No | `GetWorkflowRequest` |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/cancel` | `cancelWorkflow` | Router | No | `CancelWorkflowRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/events` | `listWorkflowEvents` | Executor only | No | `GetWorkflowEventsRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/export` | `exportWorkflow` | Executor only | No | `ExportWorkflowRequest` |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/fork` | `forkWorkflow` | Router | No | `ForkWorkflowRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/notifications` | `listWorkflowNotifications` | Executor only | No | `GetWorkflowNotificationsRequest` |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/resume` | `resumeWorkflow` | Router | No | `ResumeWorkflowRequest` |
| `POST` | `/v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/rewind` | `rewindWorkflow` | Router | No | `RewindWorkflowRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/steps` | `listWorkflowSteps` | Router | No | `ListStepsRequest` |
| `GET` | `/v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/streams` | `listWorkflowStreams` | Executor only | No | `GetWorkflowStreamsRequest` |
| `GET` | `/v2/orgs/{orgName}/audit-logs` | `listAuditLogs` | Relay store | Yes | N/A |
| `GET` | `/v2/orgs/{orgName}/domain-claims` | `listDomainClaims` | Relay store | Yes | N/A |
| `POST` | `/v2/orgs/{orgName}/domain-claims` | `requestDomainClaim` | Relay store | Yes | N/A |
| `DELETE` | `/v2/orgs/{orgName}/domain-claims/{domain}` | `releaseDomainClaim` | Relay store | Yes | N/A |
| `POST` | `/v2/orgs/{orgName}/join` | `joinOrg` | Relay store | Yes | N/A |
| `GET` | `/v2/orgs/{orgName}/members` | `listMembers` | Relay store | Yes | N/A |
| `DELETE` | `/v2/orgs/{orgName}/members/{username}` | `removeMember` | Relay store | Yes | N/A |
| `PUT` | `/v2/orgs/{orgName}/members/{username}/roles/{roleName}` | `grantRole` | Relay store | Yes | N/A |
| `GET` | `/v2/orgs/{orgName}/permissions` | `listPermissions` | Relay store | No | N/A |
| `GET` | `/v2/orgs/{orgName}/roles` | `listRoles` | Relay store | Yes | N/A |
| `POST` | `/v2/orgs/{orgName}/roles` | `createRole` | Relay store | Yes | N/A |
| `DELETE` | `/v2/orgs/{orgName}/roles/{roleName}` | `deleteRole` | Relay store | Yes | N/A |
| `POST` | `/v2/orgs/{orgName}/secrets` | `generateSecret` | Relay store | Yes | N/A |
| `GET` | `/v2/orgs/{orgName}/tokens` | `listTokens` | Relay store | No | N/A |
| `DELETE` | `/v2/orgs/{orgName}/tokens/{tokenName}` | `deleteToken` | Relay store | No | N/A |
| `POST` | `/v2/orgs/{orgName}/tokens/{tokenName}` | `createToken` | Relay store | No | N/A |
| `PATCH` | `/v2/orgs/{orgName}/tokens/{tokenName}` | `updateToken` | Relay store | No | N/A |
| `POST` | `/v2/users` | `registerUser` | Relay store | Yes | N/A |
| `GET` | `/v2/users/me` | `getCurrentUser` | Relay store | Yes | N/A |

Relay serves additional routes of its own that are not operations in the
vendored document. The workflow extensions are:

- `POST /v2/orgs/{orgName}/apps/{appName}/workflows/enqueue`
- `POST /v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/send`
- `GET /v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/event?key=`
- `PUT /v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/attributes`
- `POST /v2/orgs/{orgName}/apps/{appName}/workflows/bulk-rewind`

The workflow extensions use the Direct and Hybrid data plane. Attached returns
`501 Not Implemented`, and a read-only Direct connection returns `403
Forbidden` for the writes (enqueue, send, attribute update, and bulk rewind).
Relay also serves operational routes of its own: the organisation listing, the
needs-attention summary, lifecycle event streams over server-sent events, and
the Prometheus `/v1/metrics` endpoint. The five workflow extensions are
described in [Relay API
contract](../design/relay-api-contract.md#relay-extensions) and [Direct
mode](../usage/direct.md). They are absent from the table above because it
inventories the vendored document, not Relay's whole API.

## Schema and parameter constraints

The OpenAPI document defines strict validation patterns and formats across
common identifiers and error models.

### Identifier constraints

1. **Organization name (`orgName`)**:
   * Minimum length: 3
   * Maximum length: 30
   * Character pattern: `^[a-z0-9_]+$`
   * Combined regular expression: `^[a-z0-9_]{3,30}$`
   * Applies to all `/v2/orgs/{orgName}/...` path segments.

2. **Application name (`appName`)**:
   * Minimum length: 3
   * Maximum length: 256 characters (raised from 30 in the vendored contract;
     Relay validates and stores names up to 256 characters).
   * Character pattern: `^[a-z0-9-_]+$`
   * Combined regular expression: `^[a-z0-9-_]{3,256}$` at the API layer
     (Go validation, which supports the quantifier). The PostgreSQL check
     constraint uses a character-set check plus a `char_length` range
     instead, because PostgreSQL rejects regexp repetition counts above 255.
   * Allows lowercase alphanumeric characters, hyphens, and underscores.

### Error response format

Every non-success response across the entire OpenAPI specification is typed as
`application/problem+json` referencing the `ErrorModel` schema, complying with
RFC 9457 (Problem Details for HTTP APIs):

```json
{
  "$schema": "//schemas/ErrorModel.json",
  "type": "about:blank",
  "title": "Bad Request",
  "status": 400,
  "detail": "Human-readable explanation of the specific error.",
  "instance": "https://example.com/error-log/abc123",
  "errors": [
    {
      "location": "body.appName",
      "message": "appName does not match pattern",
      "value": "INVALID NAME"
    }
  ]
}
```

Key fields in `ErrorModel`:
* `type`: URI reference to error documentation (default: `about:blank`).
* `title`: Short summary of the problem type (does not change across instances).
* `status`: HTTP status code integer.
* `detail`: Explanation specific to this occurrence.
* `instance`: URI reference identifying this occurrence.
* `errors`: Optional array of `ErrorDetail` objects containing `location`
  (path or body selector), `message` (error explanation), and `value` (offending input).

## OIDC and authentication segmentation

The specification includes 16 operations tagged with `x-dbos-requires-oauth: true`:
* User registration and current profile: `POST /v2/users`, `GET /v2/users/me`
* Organization management: `GET /v2/orgs/{orgName}`, `PATCH /v2/orgs/{orgName}`,
  `POST /v2/orgs/{orgName}/join`, `POST /v2/orgs/{orgName}/secrets`
* Member management: `GET /v2/orgs/{orgName}/members`,
  `DELETE /v2/orgs/{orgName}/members/{username}`,
  `PUT /v2/orgs/{orgName}/members/{username}/roles/{roleName}`
* Role management: `GET /v2/orgs/{orgName}/roles`, `POST /v2/orgs/{orgName}/roles`,
  `DELETE /v2/orgs/{orgName}/roles/{roleName}`
* Domain claims: `GET /v2/orgs/{orgName}/domain-claims`,
  `POST /v2/orgs/{orgName}/domain-claims`,
  `DELETE /v2/orgs/{orgName}/domain-claims/{domain}`
* Audit logging: `GET /v2/orgs/{orgName}/audit-logs`

In self-hosted deployments where authentication is not configured, these
routes respond with HTTP 404 Problem Details rather than 403 Forbidden, with the
detail `Endpoint requires OAuth and is not available in no-auth mode`. The
compatibility tiers are milestone gates, not runtime modes; see
[Compatibility tiers](../design/compatibility-tiers.md) and the
[Relay API contract](../design/relay-api-contract.md).

## Schema fields and divergence notes

Several schemas in the vendored specification represent DBOS Cloud proprietary
managed infrastructure (such as managed RDS, managed VMs, and cloud domain routing)
or are deferred to later compatibility tiers:

1. **Cloud infrastructure fields in `Organization`**:
   * `defaultRdsInstanceClassType`: Proprietary RDS instance sizing.
   * `maxApps`, `maxConductorApps`, `maxDatabaseInstances`, `maxVms`, `maxTeamMembers`:
     Cloud tenant quota limits.
   * `subscriptionPlan`: DBOS Cloud billing tier (e.g. "free", "pro", "teams").
   * Relay returns sensible defaults (or null) for self-hosted instances rather
     than emulating proprietary billing entities.

2. **Autoscaling policies and recommendations (`AutoscalePolicy`, `QueueAutoscale`, `RolloutPolicy`)**:
   * `QueueAutoscale` computes recommended replica counts for external scalers (KEDA).
   * Implemented per [ADR 0012](../adr/0012-autoscaling-policy-support.md):
     policies are stored per application in Relay's database, the named queue
     is validated on write through the router (a live executor, or the
     Direct/Hybrid application database), and recommendations are computed
     from the queue definition and backlog counts the router returns.
   * Relay returns 404 Problem Details when reading autoscale recommendations or policies for an application with no stored policy.

3. **Domain claims (`DomainClaim`)**:
   * `requestDomainClaim`, `listDomainClaims`, `releaseDomainClaim`.
   * On DBOS-managed Conductor these manage DNS and TLS termination on
     cloud infrastructure with vendor approval. On self-hosted Relay they
     take effect immediately and drive local organization auto-enrollment.

4. **Cloud-specific fields in `UserProfile`**:
   * `isDbosAdmin`, `subscriptionPlan`.

5. **Cloud host identifier in `Executor`**:
   * `hostId` represents cloud VM instance identifiers; Relay populates `executorId`,
     `hostname`, `appVersion`, `language`, and `executorMetadata` from executor
     registrations.

6. **Workflow `restart` wire message**:
   * `restart` exists in the Java SDK but not the Go SDK
     (`dbos-transact-golang` commit `fb3e33e0b4c3c709b9271eb935adce5eaf9386f5`),
     which is Relay's protocol reference; Python and TypeScript removed it.
     Relay leaves it unimplemented; resume, fork, fork-from-failure, and
     rewind cover the recovery paths.
     See [the protocol reference](../protocol/executor-ws.md).

7. **Autoscaling queue partition restriction**:
   * The vendored contract dropped "not be partitioned" from the
     `AutoscalePolicy.queue` description and added per-partition limits
     to `Queue`. Relay accepted partitioned queues on 2026-12-15, sizing
     them by queue-wide concurrency parameters and ignoring per-partition
     limits, matching the public Conductor autoscaling docs
     ([upstream autoscaling docs](https://docs.dbos.dev/production/autoscaling),
     confirmed 2026-12-15). The divergence is resolved.

8. **Application name length**: Resolved. Relay's `validateAppName` now
    enforces 3 to 256 characters, matching the vendored contract. The
    PostgreSQL check constraint was widened to a character-set and length
    check (`name ~ '^[a-z0-9\-_]+$' AND char_length(name) BETWEEN 3 AND 256`)
    and the SQLite constraint to `length(name) <= 256` via migration 0010.
    Rolling back across 0010 is refused before the down migration runs when
    any application name exceeds 255 characters, leaving the schema clean at
    version 10 with rows intact. The declarative validator already accepted
    3-256.

The contract-level view of Relay's documented divergences, including the
Direct schema guard and the archive opt-in, is in [Relay API
contract](../design/relay-api-contract.md#documented-divergences).
