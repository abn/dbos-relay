---
type: Log Entry
title: "Allow partitioned queues in autoscaling policies using queue-wide concurrency limits."
description: "Allow partitioned queues in autoscaling policies using queue-wide concurrency limits."
tags: [log, update]
kind: Update
status: stable
---

Relay previously rejected partitioned queues in autoscaling policies with a 400 error.
The public Conductor autoscaling docs state that partitioned queues are sized by their
queue-wide concurrency parameters, with per-partition limits ignored
([upstream autoscaling docs](https://docs.dbos.dev/production/autoscaling), confirmed 2026-12-15).

This change removes the rejection so `SetAutoscalingPolicy` accepts partitioned queues.
Recommendations for partitioned queues use `workerConcurrency` and `concurrency` from the
queue definition, exactly as upstream does.

Changed files:

- `internal/api/autoscale.go`: removed the partitioned-queue
  rejection in `SetAutoscalingPolicy`.
- `internal/api/autoscale_test.go`: replaced the rejection
  test with an acceptance test and added a partitioned-queue recommendation test that
  verifies queue-wide concurrency is used and per-partition limits are ignored.
- [`docs/usage/autoscaling.md`](../../usage/autoscaling.md): removed the note about
  rejecting partitioned queues, added queue-wide sizing explanation with upstream citation,
  and updated the errors table.
- [`docs/adr/0012-autoscaling-policy-support.md`](../../adr/0012-autoscaling-policy-support.md):
  added a 2026-12-15 addendum resolving the open divergence.
- [`docs/discovery/rest-surface.md`](../../discovery/rest-surface.md): updated the
  partition-restriction entry to mark the divergence as resolved.
