---
type: Guide
title: Autoscaling
description: Queue-driven executor recommendations for external scalers.
order: 8
status: draft
---

# Autoscaling

Relay computes how many executors each application version needs from
queue backlog, so autoscalers like KEDA can size deployments per version,
drain old versions to zero, and drive rollouts. Relay recommends counts;
it never scales anything itself. See [ADR
0012](../adr/0012-autoscaling-policy-support.md) for the design.

This follows the upstream contract
([upstream autoscaling docs](https://docs.dbos.dev/production/autoscaling),
confirmed 2026-09-21).

## Attaching a policy

A policy names the queue whose backlog drives the executor count:

```bash
curl -X PUT "$RELAY/v2/orgs/my-org/apps/my-app/autoscaling-policy" \
  -H "Authorization: Bearer $RELAY_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"queue": "orders"}'
```

Relay validates the queue against a running executor before storing the
policy. The queue must exist and must have a worker concurrency set;
otherwise the write is rejected with 400. Partitioned queues are
accepted: they are sized by their queue-wide concurrency parameters
(`workerConcurrency` and `concurrency`), and per-partition limits are
ignored, matching the public Conductor autoscaling docs
([upstream autoscaling docs](https://docs.dbos.dev/production/autoscaling),
confirmed 2026-12-15). The
optional `rollout` section caps old versions during rollouts:

```json
{
  "queue": "orders",
  "rollout": {
    "maxOldApplicationVersions": 2,
    "maxExecutorsForOldApplicationVersions": 1
  }
}
```

`GET` the same path reads the stored policy (404 when none is set);
`DELETE` turns autoscaling off (204 even when no policy was stored; the
audit entry records whether one was removed). Setting and deleting require
`application.write`.

## Reading recommendations

Per version (for a KEDA scaler polling one deployment):

```bash
curl -H "Authorization: Bearer $RELAY_API_KEY" \
  "$RELAY/v2/orgs/my-org/apps/my-app/autoscale/versions/latest"
```

All versions at once (for an operator owning every deployment):

```bash
curl -H "Authorization: Bearer $RELAY_API_KEY" \
  "$RELAY/v2/orgs/my-org/apps/my-app/autoscale"
```

Each entry reports `applicationVersion`, `isLatest`,
`desiredExecutors`, `queueName`, `queueDepth`, and `observedAt`.

## How the count is computed

Backlog is the `ENQUEUED` plus `PENDING` depth on the policy queue,
counted per application version from executor-reported listings:

```
desiredExecutors = ceil(queueDepth / workerConcurrency)
```

Only runnable work counts. A queue-only listing also reports `DELAYED`
and `SUSPENDED` workflows, and both are excluded from `queueDepth`:
`DELAYED` work waits for its delay to expire, and a `SUSPENDED` workflow
is parked in the database by a suspended `Recv` or `Sleep`, until a
`Send` or its timer re-enqueues it (Go SDK v1.11.0, `dbos/aliases.go`,
commit `a3d4f8cbcf05`). A row with a missing or unknown status is not
counted either. This matches the public autoscaling docs, which define
`queueDepth` as the `ENQUEUED` and `PENDING` backlog
([upstream autoscaling docs](https://docs.dbos.dev/production/autoscaling),
confirmed 2026-12-16), and the Conductor v0.22.0 release note that
"autoscaling no longer keeps an old application version's executors
running for its suspended workflows"
([Conductor release notes](https://docs.dbos.dev/conductor/self-hosting/release-notes#v0220),
confirmed 2026-12-16).

An old version whose only remaining work is suspended or delayed
therefore recommends zero executors and can scale to zero. That is not a
signal that its deployment can be retired: suspended or delayed work may
become runnable later and needs an executor of its original application
version. Retiring the deployment requires a separately documented
mechanism to reassign, upgrade, or drain that work.

A queue-level concurrency limit additionally caps the recommendation at
`ceil(concurrency / workerConcurrency)`. Partitioned queues are sized
by these same queue-wide parameters; per-partition limits are not
considered, as documented in the public Conductor autoscaling docs
([upstream autoscaling docs](https://docs.dbos.dev/production/autoscaling),
confirmed 2026-12-15). The latest version is always
reported with at least one executor; an old version with no runnable
work is omitted and sized to zero, not marked for retirement.
`maxExecutorsForOldApplicationVersions` caps every old version, and at
most `maxOldApplicationVersions` old versions are listed (default 0:
latest only). Old versions are ordered most recently connected first.
The latest version resolves from the recorded latest version when set,
otherwise from the most recently connected executor, otherwise from the
lexicographic maximum of known versions. When no version is known at all
(no recorded latest, no executors, no backlog), the all-versions endpoint
returns an empty list rather than inventing a version; the single-version
endpoint still honors an explicitly recorded latest at its minimum of one.

## KEDA example

One `ScaledObject` per version deployment, mapping the absolute count
one-to-one to replicas:

```yaml
apiVersion: keda.sh/v1alpha1
kind: ScaledObject
metadata:
  name: my-app-latest
spec:
  scaleTargetRef:
    name: my-app-v2
  minReplicaCount: 1
  maxReplicaCount: 32
  triggers:
    - type: metrics-api
      metadata:
        url: "https://relay.example.com/v2/orgs/my-org/apps/my-app/autoscale/versions/latest"
        valueLocation: "desiredExecutors"
        authMode: "bearer"
```

## Errors

| Status | Meaning |
| --- | --- |
| `400` | The policy names no queue, an unknown queue, a queue without worker concurrency, or a negative rollout cap. |
| `404` | No autoscaling policy is stored, or the requested version was never registered. |
| `502` / `503` | No healthy executor answered the queue or backlog query. |
