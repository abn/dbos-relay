---
type: Log Entry
title: "Documented the Direct mode schema generation policy: schema 142 is primary, older generations migrate through the previous Relay release line, and Relay never mutates application schemas."
description: "Documented the Direct mode schema generation policy: schema 142 is primary, older generations migrate through the previous Relay release line, and Relay never mutates application schemas."
tags: [log, update]
kind: Update
status: stable
---

Recorded the Direct mode schema generation policy in [ADR
0017](../../adr/0017-direct-schema-generation-policy.md): schema 142 is the
primary engine, schema 123 through 125 transition on the previous Relay release
line for at least six months after this release, and schema 130 plus intermediate
generations are migration targets. Relay never migrates or adds objects to an
application system database, and removing it leaves the DBOS schema and state
intact. A below-floor schema is refused at client initialization, leaving the
data plane unavailable (typically HTTP 503); the 409 schema guard covers an
initialized client whose generation is newer than tested or could not be
confirmed.

Updated [Supported SDKs](../../usage/supported-sdks.md), [Direct
mode](../../usage/direct.md), [Doctor preflight](../../usage/doctor.md),
[Migrating from Conductor](../../usage/from-conductor.md), [Operations and
migrations](../../usage/operations.md), [Data-plane access via SDK
client](../../architecture/dataplane.md), [Multi-SDK verification
matrix](../../testing/verify-sdk.md), and the [provenance
ledger](../../discovery/provenance.md) for the current generation, the upgrade
diagnostics, the legacy window, and the Go SDK v1.11.0 pin. Migration-path
fixtures at 123, 125, and 130 are documented as planned, not current evidence.
The verification matrix now records that Attached Cell 3 runs Relay HTTP API
reads while its Go SDK payload-parity reference read is skipped below schema
142 with a logged and reported note.
