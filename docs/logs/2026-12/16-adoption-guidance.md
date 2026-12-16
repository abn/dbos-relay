---
type: Log Entry
title: "Add support, access, portability, and unsupported-surface guidance."
description: "Add support, access, portability, and unsupported-surface guidance."
tags: [log, update]
kind: Update
status: stable
---

Add support, access, portability, and unsupported-surface guidance.

Added [Support](../../usage/support.md), which states community best effort
with no SLA, points at the public repository for questions and security
reports, summarizes the supported SDK and schema generations, and links the
reference deployment and cost guidance.

Added [Database access](../../usage/access.md) with PostgreSQL read-only and
read-write role examples for the `dbos` schema, the role, ownership, and
connection requirements behind them, the SQLite file-permission model,
credential handling, and verification through `relay doctor` and a safe
staging mutation.

Added [Payload portability](../../usage/portability.md), covering native
Python pickle, TypeScript superjson, and Go gob or Go JSON payloads, the
portable JSON recommendation, external object stores as an enterprise
application boundary, archiving and retention limits, and migration ordering.

Added [Unsupported surfaces](../../usage/unsupported.md), distinguishing API
routes that do not exist (generic 404, 405 for a known path with the wrong
method), Direct mode operations that need a live executor and return 503
without one, and enterprise or closed surfaces such as archive, metrics
history and live telemetry, saved views, organisation limits, entitlements,
workspaces, client-through-Conductor, sharding, and auto-upgrade.

Linked the new pages from [the bundle index](../../index.md) and [the usage
index](../../usage/index.md).
