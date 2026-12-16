---
type: Log Entry
title: "Make autoscaling backlog counts suspension-aware by excluding suspended and delayed workflows."
description: "Make autoscaling backlog counts suspension-aware by excluding suspended and delayed workflows."
tags: [log, update]
kind: Update
status: stable
---

Autoscaling backlog now counts only `ENQUEUED` and `PENDING` workflows.
The queue-only executor listing also returns `DELAYED` and `SUSPENDED`
work, which is not runnable and no longer keeps old application versions
alive in the recommendations. A version sized to zero this way is not
automatically safe to retire: suspended or delayed work may become
runnable later and needs an executor of its original version. Missing or
unknown statuses are not counted.
The public autoscaling docs define `queueDepth` as the `ENQUEUED` plus
`PENDING` backlog
([upstream autoscaling docs](https://docs.dbos.dev/production/autoscaling),
confirmed 2026-12-16).

- [`docs/usage/autoscaling.md`](../../usage/autoscaling.md) documents the
  suspension-aware count and its effect on old-version sizing and
  retirement.
- [`docs/adr/0012-autoscaling-policy-support.md`](../../adr/0012-autoscaling-policy-support.md)
  records the decision in a 2026-12-16 addendum.
