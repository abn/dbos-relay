---
type: Log Entry
title: "Add the schema-142 upgrade runbook and the Relay-owned API contract reference."
description: "Add the schema-142 upgrade runbook and the Relay-owned API contract reference."
tags: [log, update]
kind: Update
status: stable
---

Add the schema-142 upgrade runbook and the Relay-owned API contract reference.

Added [Upgrading to schema generation 142](../../usage/upgrading.md), the
operator journey for an application system database and a Relay control-plane
database moving to Direct schema 142. It covers generation identification with
`relay doctor`, the cohort decisions, the separate snapshots and upgrade steps,
read-write enablement, the archive and delete opt-in, rollback through
snapshots, and the control-plane metadata that is not imported from Conductor.
It states that the migration-path fixtures at 123, 125, and 130 are planned and
not present evidence.

Added [Relay API contract](../../design/relay-api-contract.md), which records
Relay's owned API, the frozen Conductor compatibility subset for supported
clients and `dbosctl`, Relay's extension routes, the documented divergences,
and how contract changes are versioned.

Reconciled [REST surface inventory](../../discovery/rest-surface.md) with the
implemented surface and ADR 0016: the compatibility framing, Direct and Hybrid
precedence, the no-auth identity response, the operation inventory at 66
operations, the Relay extension routes, and the resolved divergence notes.
Updated the [compatibility tiers](../../design/compatibility-tiers.md),
[usage index](../../usage/index.md), [bundle index](../../index.md),
[Migrating from Conductor](../../usage/from-conductor.md), [Operations and
migrations](../../usage/operations.md), [Supported SDKs](../../usage/supported-sdks.md),
and [design index](../../design/index.md).
