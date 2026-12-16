---
type: Log Entry
title: "Fail closed on observable sharded workflows and document schema-142 archive and external-storage boundaries."
description: "Fail closed on observable sharded workflows and document schema-142 archive and external-storage boundaries."
tags: [log, update]
kind: Update
status: stable
---

Direct mode now refuses any public SDK result that carries a shard key. The
SDK client is always configured without sharding or external stores, and a
result carrying `ShardKey`, `ParentShardKey`, or a step or schedule shard key
poisons the client: later reads and mutations return a typed refusal until
Relay restarts. The REST surface maps that refusal to HTTP 409 Conflict
instead of the generic 503. On PostgreSQL a shard-keyed system schema is
already refused by the Go client at connection time; SQLite has no such
startup check, and with sharding disabled the client does not load shard keys into
workflow read results, so the row-level refusal is a future-SDK backstop. `relay doctor`
now names the PostgreSQL schema case explicitly.

Explicit delete and row-deleting retention now refuse with a typed error
unless the data-plane entry sets `allow_unverified_delete: true`, mapped to
HTTP 409 Conflict with the opt-in guidance. Cancel-only retention proceeds.
The limits of the public client are recorded in [Direct
mode](../../usage/direct.md), [Workflow retention](../../usage/retention.md),
and [Data-plane access via SDK
client](../../architecture/dataplane.md): `archive_pending` and external-object
ownership have no client accessor, and the SDK's delete does not touch
external objects or stores, so Relay cannot inspect or clean them.
