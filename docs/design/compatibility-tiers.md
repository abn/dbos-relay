---
type: Reference
title: Compatibility tiers
description: The compatibility gates that order the work and define done.
order: 2
status: draft
---

# Compatibility tiers

Work is ordered by compatibility rather than by feature. Each tier is a gate,
and a gate opens on a demonstration with captured output.

| Tier | Scope | Gate |
| --- | --- | --- |
| Connect | Executor handshake, authentication, heartbeat, executor listing | Sample applications in at least two SDK languages appear in the executor listing |
| Observe | Read operations across workflows, queues, schedules, steps, events, notifications, streams, and aggregates | The conformance suite and the upstream client's read commands pass |
| Operate | Cancel, resume, rewind, fork, delete, and the bulk cancel/resume/fork/delete forms; schedule control; export and import; versions | Conformance and the upstream client's mutation commands pass |
| Recover | Disconnected and dead state machine, recovery dispatch, confirmation, executor cleanup | Chaos test: kill one executor of several, every workflow completes elsewhere, no outcome runs twice |
| Scale | Ownership and peer forwarding, metrics, alert rules, retention, audit log | Two instances behind a proxy route correctly and a metrics scrape works |
| Dashboard | The web interface | Manual acceptance checklist |
| Identity | OIDC, users, organisations, roles, permissions, API key management (create, rename, revoke), and the operations that require them | The upstream client's device login works against Relay and a test identity provider in CI |

The tiers are also the milestone plan. A tier is never partially claimed. If
the acceptance condition has not been demonstrated, the tier is open, however
much of its code exists.

## Status

The tiers are capability gates, not a commitment to track Conductor operation
by operation. [ADR 0016](../adr/0016-relay-owned-api-contract.md) makes Relay's
own API contract authoritative and treats Conductor HTTP and WebSocket
compatibility as a bounded layer for supported clients. The frozen subset,
Relay's extensions, and the documented divergences are in the [Relay API
contract](relay-api-contract.md). A tier gate is proved through that
compatibility surface; it does not claim every upstream operation.
