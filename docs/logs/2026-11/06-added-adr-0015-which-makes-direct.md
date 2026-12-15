---
type: Log Entry
title: "Added ADR 0015, which makes Direct mode a first-class integration through the MIT Go client and the application system database. It pins the client at v1.7.0 so one client covers both post-split schema cohorts, records the read-only default, the read-write allowlist, the recovery path through ReenqueueForRecovery with a liveness signal, the schema 123 through 125 window, portable JSON writes, and the decision to retire the legacy v1.3.0 data-plane fallback."
description: "Added ADR 0015, which makes Direct mode a first-class integration through the MIT Go client and the application system database. It pins the client at v1.7.0 so one client covers both post-split schema cohorts, records the read-only default, the read-write allowlist, the recovery path through ReenqueueForRecovery with a liveness signal, the schema 123 through 125 window, portable JSON writes, and the decision to retire the legacy v1.3.0 data-plane fallback."
tags: [log, creation]
kind: Creation
status: stable
---

Added [ADR 0015](../../adr/0015-direct-mode-system-database.md), which makes Direct mode a first-class integration through the MIT Go client and the application system database. It pins the client at `v1.7.0` so one client covers both post-split schema cohorts, records the read-only default, the read-write allowlist, the recovery path through `ReenqueueForRecovery` with a liveness signal, the schema 123 through 125 window, portable JSON writes, and the decision to retire the legacy `v1.3.0` data-plane fallback.
