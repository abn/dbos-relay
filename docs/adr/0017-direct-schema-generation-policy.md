---
type: Decision
title: ADR 0017 - Direct mode schema generation policy
description: Make the current DBOS schema generation the primary Direct engine and treat application schema upgrades as an explicit operator journey.
order: 17
status: accepted
---

# ADR 0017 - Direct mode schema generation policy

## Status

Accepted. This release upgrades the Direct engine to the current generation,
fails unsupported generations closed with actionable diagnostics, and documents
the transition. A frozen compatibility bridge for legacy generations is not
part of this decision and is not shipped.

## Status update 2026-12-16

SQLite migration-path fixtures for the 123, 125, and `v1.10.0` schema-130
cohorts are now present under `tests/migration`, with provenance in
`tests/migration/README.md`. They prove that a database at one of those
generations is refused with the actionable diagnostic, upgraded with the public
SDK `dbos.Migrate` API to 142, and then served a workflow list read. The
schema-130 fixture records SQLite migration 129 because migration 130 is
PostgreSQL-only. PostgreSQL migration-path fixtures are not added; live
PostgreSQL and SQLite cells remain at 142. The acceptance-time text in
decision point 7 is kept as history. The decision against a per-generation
runtime is unchanged. See [Upgrading to schema generation
142](../usage/upgrading.md) and [Supported SDKs](../usage/supported-sdks.md).

## Context

[ADR 0015](0015-direct-mode-system-database.md) made Direct mode a first-class
integration through the MIT Go client and pinned Go SDK `v1.7.0`, which requires
system database schema 123. The supported window was schema 123 through 125,
covering the first post-split releases and the releases after them.

The schema has moved on. The Go, Python, and TypeScript SDKs share one system
database migration trajectory, and the current generation is schema 142: Go
`v1.11.0`, Python `3.8.0`, and TypeScript `v5.8`. Java follows a separate path
and is at schema 130 in `1.4.0`. Intermediate generations exist per language,
for example 130, 131, 132, and 136, because each SDK adds migrations on its own
schedule before the others catch up.

A pinned old client now costs more than it did. It is several generations
behind the SDKs it serves, so every new Direct capability has to be either
skipped or back-ported around a client that no longer reflects current DBOS
semantics. It also commits Relay to carrying a growing set of generation
fixtures and to guessing which intermediate generations behave like the tested
ones. The first post-split cohort is no longer the only cohort: applications
have upgraded, and new ones start at the current generation.

Relay reaches the application system database through the official client. The
client's `NewClient` constructor sets `SkipMigrations: true` and verifies the
schema instead of creating or migrating it. The application owns its schema,
its migrations, and its data.

## Decision

Relay follows the current DBOS schema generation for Direct mode. It does not
maintain a permanent runtime for every generation.

The rules are:

1. **The current generation is primary.** This release's Direct engine is built
   on Go SDK `v1.11.0`, which requires schema 142. Python `3.8.0` and TypeScript
   `v5.8` are the same generation. New Direct capabilities are implemented and
   tested against 142 only.

2. **No permanent multi-generation runtime.** One Relay release line serves one
   schema generation as its primary engine. Existing Direct users at schema 123
   through 125 stay on the previous Relay release line during a bounded
   transition while they upgrade their application schema with their DBOS SDK's
   system schema migration command.
   The previous line remains the supported legacy path for at least six months
   after this release ships. The exact sunset date is published in the release
   notes, and the line receives fixes, not features. A frozen compatibility
   bridge is a possible later decision, and it would need a fixed sunset before
   it is built; it is not shipped here.

3. **Other generations are migration targets.** Schema 130 and the intermediate
   Python and TypeScript generations are waypoints on the upgrade path to 142,
   not permanent support targets. Relay does not promise a runtime for each of
   them. An application at one of those generations upgrades its system
   database with its SDK's system schema migration command and then moves to
   the current Relay release. Java
   Direct mode remains a separate future decision; Java `1.2.0` stays on
   Attached mode at schema 114.

4. **Relay never mutates the application schema.** Relay does not run
   application migrations or DDL, and it does not add Relay-owned tables,
   columns, indexes, triggers, functions, or configuration to the application
   system database. The client verifies only, with `SkipMigrations: true`, and
   Relay issues no raw SQL against `dbos.*`. Read-write operations change DBOS
   workflow state through the client's own operations; they do not create
   Relay-owned objects. Removing Relay leaves the DBOS application state and
   schema intact and compatible with Conductor.

5. **Unsupported generations fail closed with actionable diagnostics, and the
   failure is reported where it happens.** A database below the required
   generation is refused when the SDK client is initialized, rather than read
   with guessed columns. The server log and `relay doctor` carry the actionable
   diagnostic: the detected and required versions, and the remedy to migrate
   the application system database with its SDK or use Attached mode. The
   previous Relay release line is the transition path for 123 through 125
   post-split applications, not a doctor remedy. A below-floor refusal leaves
   the data plane unavailable, so HTTP routes take the unavailable path,
   typically 503 Service Unavailable; they are not schema-guard conflicts.

   Once a client is initialized, the schema guard handles a generation newer
   than the tested one or one whose version cannot be confirmed. HTTP mutation
   routes for those cases return the structured problem-details error with HTTP
   409 Conflict. The exact version is captured from the client's diagnostic
   log; when it cannot be confirmed, doctor warns that it could not confirm it
   rather than naming a version. Schema upgrades are run by the user through
   the application's DBOS SDK, never by Relay.

6. **Support follows the generation, not every intermediate schema.** Relay
   moves its engine when a generation becomes the current release for the SDKs
   it supports, after a canary run against the real client and an updated
   fixture set. The support unit is the shared generation, not each language's
   migration number. A legacy line receives fixes, not features. The minimum
   legacy window is six months after the current release ships; the exact
   sunset date is published in the release notes.

7. **The test matrix is bounded and reports what exists.** When this ADR was
   accepted, the live cross-language fixtures ran at 142, with Python `3.8.0`
   and TypeScript `v5.8`, unit schema-guard tests exercised synthetic versions
   below, at, and above the boundary plus an unknown version, and migration-path
   fixtures at 123, 125, and 130 were the planned target rather than present
   evidence. The planned target was to prove that a database at one of those
   generations is refused with the actionable diagnostic or upgraded with the
   SDK's system schema migration command to 142 and then served, and that the
   previous release line remains available for 123 through 125 during the
   transition.

   As of the 2026-12-16 status update, SQLite migration-path fixtures at 123,
   125, and the `v1.10.0` schema-130 cohort are present under `tests/migration`
   and prove below-floor refusal with the actionable diagnostic, upgrade with
   the SDK's system schema migration command to 142, and then served workflow
   list reads. They are SQLite fixtures only: PostgreSQL migration-path
   fixtures are not added, and the live PostgreSQL and SQLite cells remain at
   142.

This record amends ADR 0015 decision point 4 (the bounded schema window) and
its `v1.7.0` rationale. It does not change ADR 0015's access mechanism,
liveness, payload, or database-support rules.

## Consequences

- Applications on the first post-split cohort have a clear, bounded path:
  stay on the previous Relay line for at least six months after this release,
  upgrade the application schema, then move forward. No application is
  silently stranded, and no old generation becomes a permanent second engine.
- Relay can adopt new client capabilities without maintaining parallel
  implementations for old schemas.
- The test matrix stays finite. The current evidence is the primary 142 cell,
  synthetic guard tests, and the SQLite migration-path fixtures at 123, 125,
  and the `v1.10.0` schema-130 cohort; the fixtures are a bounded addition, not
  a conformance lane per generation. No PostgreSQL migration-path fixture is
  added.
- Schema upgrades are an operator action with real downtime and rollback
  risk. The documentation and `relay doctor` must make the required step and
  the snapshot-first advice visible before a cutover.
- Removing Relay is safe for the application database. The DBOS application
  keeps its schema, state, and Conductor compatibility.
- Users at 130 and intermediate generations must upgrade rather than expect a
  per-generation runtime. That is a deliberate reduction in support surface.

## Alternatives considered

1. **Freeze on `v1.7.0` and keep the 123 through 125 window.** Rejected. It
   leaves Relay on an old client while the SDKs advance, blocks new Direct
   capabilities, and grows the cost of every later jump. The previous release
   line already gives 123 through 125 users a transition path.

2. **Jump to 142 with no transition.** Rejected. A Direct user at 123 through
   125 would have to upgrade the application schema before they could run any
   current Relay release, with no supported intermediate line. The previous
   release line bounds that gap without shipping a bridge.

3. **Run every generation forever.** Rejected. It multiplies fixtures,
   semantic tests, and payload handling, and it has no sunset. Generations
   differ in migration lists and per-language behaviour, so "support all" is a
   promise Relay cannot test honestly.

4. **Write a raw SQL adapter to smooth over generations.** Rejected. It
   violates the client-first rule in AGENTS.md and ADR 0015, would reimplement
   DBOS semantics against a schema Relay does not own, and would still need a
   generation-specific schema window. An adapter for a client gap would need
   its own ADR with ownership, fencing, serialization, and fail-closed rules.

## Sources

- `dbos-inc/dbos-transact-golang` tag `v1.11.0`, commit
  `a3d4f8cbcf057b0bc3171aa51539725c8bdc0583`, published 2026-12-15. The public
  MIT source has `dbos/dbos.go` `NewClient` setting `SkipMigrations: true`, and
  `dbos/internal/sysdb/system_database.go` whose migration list ends at 142.
- `dbos-inc/dbos-transact-py` `3.8.0`, commit `d4418f43ce30`, and
  `dbos-inc/dbos-transact-ts` `v5.8`, commit `fd0ab21592c4`, the same schema 142
  generation. Their public MIT sources contain `DBOSClient` and the migration
  lists.
- `dbos-inc/dbos-transact-java` `1.4.0`, commit `8b5587830cea`, migration list
  ending at 130; `1.2.0` remains the Attached ceiling at schema 114.
- [Clean-room rules](../contribution/clean-room.md): the SDK sources and public
  documentation are permitted sources; no proprietary image or connector is
  used.
