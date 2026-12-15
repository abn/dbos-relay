---
type: Log Entry
title: "Cancel delayed and suspended workflows in the Direct retention timeout sweep"
description: "Extend the Direct-mode retention global-timeout sweep to cancel DELAYED and SUSPENDED workflows older than the cutoff. Add a hermetic SQLite test for DELAYED cancellation and a package-internal test that asserts the status list contains all four required statuses. Update direct and retention docs to reflect the expanded status set."
tags: [log, update]
kind: Update
status: stable
---

Extended the Direct-mode retention global-timeout sweep in `internal/dataplane/client.go` to cancel `DELAYED` and `SUSPENDED` workflows in addition to the existing `PENDING` and `ENQUEUED` statuses. Added `TestDirectSQLiteRetentionGlobalTimeoutDelayed` to prove DELAYED cancellation through the real Go client and embedded SQLite, and `TestActiveTimeoutStatusesContainsRequiredStatuses` in `timeout_statuses_test.go` to assert the status list contains all four required statuses (removing any one causes failure). Updated [Direct mode](../../usage/direct.md) and [Workflow retention](../../usage/retention.md) to document the expanded status set.
