---
type: Decision
title: ADR 0012 - Autoscaling policy support
description: Lift the v1 autoscaling non-goal and implement Conductor autoscaling policies and recommendations via executor dispatch.
order: 12
status: accepted
---

# ADR 0012 - Autoscaling policy support

## Status

Accepted

## Context

The v1 goals (`docs/design/goals.md`) declared workload autoscaling a
non-goal: the container orchestrator owns replica counts, not the metadata
control plane. Relay therefore stubbed the five autoscaling operations
(`getAutoscale`, `getAutoscaleVersion`, `getAutoscalingPolicy`,
`setAutoscalingPolicy`, `deleteAutoscalingPolicy`) with no-policy 404 and
refusal 400 responses.

The Conductor contract for these operations is fully public
(`https://docs.dbos.dev/production/autoscaling`, confirmed 2026-09-21,
and the vendored OpenAPI specification in `api/spec/openapi.json`).
Relay already dispatches every input the formula needs to a healthy
executor: queue definitions (`get_queue`) and queued-workflow listings
(`list_queued_workflows`). The remaining work is a policy row per
application plus arithmetic Relay can do itself, with no application-side
changes and no direct application database queries.

## Decision

Relay implements autoscaling policies and recommendations:

1. **Policy storage**: one autoscaling policy per application (policy
   queue plus optional rollout caps), stored in Relay's own database on
   both engines.
2. **Executor-validated writes**: `PUT` validates the queue against a
   running executor before storing, matching upstream behaviour. The
   queue must exist and must have a worker concurrency set. Partitioned
   queues are accepted and sized by their queue-wide concurrency
   parameters (`workerConcurrency` and `concurrency`); per-partition
   limits are not considered.
3. **Executor-computed recommendations**: backlog counts come from
   `list_queued_workflows` dispatch grouped by application version, and
   `desiredExecutors = ceil(queueDepth / workerConcurrency)`, capped by
   the queue concurrency limit and the policy rollout caps. The latest
   version is always reported with at least one executor.
4. **Orchestrator still owns actuation**: Relay recommends counts; it
   never scales anything itself. KEDA `ScaledObject` examples stay in
   documentation.

## Consequences

- The goals non-goal bullet is amended: the control-plane half of
  autoscaling (policies and recommendations) is in scope; actuation
  remains the orchestrator's job.
- Policy writes are audit-logged because the upstream autoscaling guide
  states policy changes appear in the audit log, even though the audit
  taxonomy page publishes no operation strings for them. Relay records
  `autoscaling_policy.set` and `autoscaling_policy.delete` (its own
  names, documented as such) against the application target.

## Addendum (2026-09-30)

The re-vendored OpenAPI document drops "not be partitioned" from the
`AutoscalePolicy.queue` description and adds per-partition limits to
`Queue`. Relay still rejected partitioned queues on write, which was
stricter than the current contract; reconciling the two was tracked as
an open divergence in [REST surface](../discovery/rest-surface.md).

## Addendum (2026-12-15)

The rejection is removed and the decision rule is updated to allow
partitioned queues, sized by queue-wide concurrency parameters
(`workerConcurrency` and `concurrency`) with per-partition limits
ignored, matching the public Conductor autoscaling docs
([upstream autoscaling docs](https://docs.dbos.dev/production/autoscaling),
confirmed 2026-12-15). The open divergence in [REST
surface](../discovery/rest-surface.md) is resolved.

## Addendum (2026-12-16)

Conductor v0.22.0 (2026-11-13) made autoscaling suspension-aware: its
release notes state that "autoscaling no longer keeps an old application
version's executors running for its suspended workflows"
([Conductor release notes](https://docs.dbos.dev/conductor/self-hosting/release-notes#v0220),
confirmed 2026-12-16). With Go SDK v1.11
(`https://github.com/dbos-inc/dbos-transact-golang` commit
`a3d4f8cbcf057b0bc3171aa51539725c8bdc0583`, `dbos/workflow.go`),
`WithFilterQueuesOnly()` returns `ENQUEUED`, `PENDING`, `DELAYED`, and
`SUSPENDED` workflows, so the queue-only listing cannot be treated as
runnable backlog. `listQueuedBacklog` now keeps only rows whose status is
`ENQUEUED` or `PENDING`, applies the same filter to the explicit `PENDING`
listing, and filters before deduplicating by workflow UUID. A missing or
unknown status is not counted. This matches the public autoscaling docs,
which define `queueDepth` as the `ENQUEUED` and `PENDING` backlog
([upstream autoscaling docs](https://docs.dbos.dev/production/autoscaling),
confirmed 2026-12-16). Suspended and delayed work therefore no longer
keeps old application versions in the recommendations. A version sized
to zero because its only work is suspended or delayed is not evidence
that its deployment can be retired: that work may become runnable later
and needs an executor of its original version, so retirement needs a
separately documented reassignment, upgrade, or drain mechanism. There
is no API schema change: `queueDepth` still reports the runnable backlog
for a version.
