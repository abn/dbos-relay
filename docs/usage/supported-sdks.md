---
type: Reference
title: Supported SDKs
description: The Attached mode ceiling, the Direct mode schema generation, and the checks for each.
order: 11
status: draft
---

# Supported SDKs

Relay has two integration modes with different support boundaries.

**Attached mode** speaks the Conductor executor WebSocket protocol. It is
bounded by the SDK releases that still contain the public connector. The
connector has left the MIT SDKs, so the boundary is now a wall rather than a
temporary ceiling.

**Direct mode** connects to the application's system database through the
official MIT Go client. It is bounded by the system database schema, not by the
SDK version. It is the path for applications on post-split SDK releases. See
[ADR 0015](../adr/0015-direct-mode-system-database.md) and [ADR
0017](../adr/0017-direct-schema-generation-policy.md).

Direct mode is implemented against the current schema generation, 142.
PostgreSQL and SQLite application system databases are supported and tested;
SQLite-compatible engines such as Turso are compatible through the client's
SQLite driver but are not covered by Relay's tests. The engine and recovery path
are covered by hermetic SQLite tests and live PostgreSQL data-plane tests; the
probe is covered by liveness tests. Python and TypeScript cross-language
coverage lives in `tests/direct`.

The two boundaries are recorded here, with the evidence behind each one.

## Support matrix

| SDK | Attached mode | Direct mode |
|---|---|---|
| Go | `v1.6.0` and below | schema 142, through the Go client |
| Python | `3.2.0` and below | schema 142, through the Go client |
| TypeScript | `5.2.11` and below | schema 142, through the Go client |
| Java | `1.2.0` and below | not yet; Java `1.2.0` (schema 114) uses Attached mode |

The Attached ceiling is an upper bound, not a recommendation. Any version at or
below it works, including versions that predate it. An unmodified application
built against a supported Attached SDK connects to Relay by pointing its
Conductor URL and key at Relay. No application code change is required; the
connection settings change.

Java `1.2.0` is the last Attached release; `1.3.0` moved the Conductor client
to the proprietary `dev.dbos:transact-enterprise` artifact. Java `1.2.0` uses
Attached mode. Its recovery path is covered by the dedicated Java recovery cell
at schema 114; see [Migrating from Conductor](from-conductor.md) for the cutover
checks.

Direct mode follows the schema generation, not the SDK version. This release's
engine requires generation 142, the current release of Go `v1.11.0`, Python
`3.8.0`, and TypeScript `v5.8`. Applications at schema 123 through 125 stay on
the previous Relay release line during a bounded transition while they upgrade
their application schema with their DBOS SDK's system schema migration command.
That line remains the legacy path
for at least six months after this release ships; the exact sunset date is in
the release notes, and it receives fixes, not features. Schema 130 and the
intermediate Python and TypeScript generations are migration targets: upgrade
with the SDK's system schema migration command rather than expecting a runtime
for each generation. A schema
below the required generation is refused at client initialization with a
diagnostic that names the detected version, the required version, and the
upgrade path. An application whose SDK still contains the public connector can
also use Attached mode; the refused data plane makes HTTP operations unavailable
rather than returning a schema-guard conflict. Relay fails Direct mutations
closed with HTTP 409 Conflict only when an initialized client's schema is newer
than 142 or its version cannot be confirmed; reads remain available. The
end-to-end upgrade procedure is in [Upgrading to schema generation
142](upgrading.md).

Java follows a separate path. Direct mode does not claim Java, and `1.2.0` at
schema 114 remains the Attached ceiling.

## Latest upstream releases

The table below records the current upstream release for each SDK as of
2026-12-15, the system database schema it targets, and the public source
commit. The Attached ceiling is unchanged. Direct mode uses generation 142 for
Go, Python, and TypeScript; Java is not a Direct target.

| SDK | Latest release | Release date | System schema | Public commit |
|---|---|---|---|---|
| Go | `v1.11.0` | 2026-12-15 | 142 | `a3d4f8cbcf05` |
| Python | `3.8.0` | 2026-12-15 | 142 | `d4418f43ce30` |
| TypeScript | `v5.8` | 2026-12-15 | 142 | `fd0ab21592c4` |
| Java | `1.4.0` | 2026-12-01 | 130 | `8b5587830cea` |
| Rust | `v0.6.0` | 2026-11-10 | 125 | `d4bdb1a6024b` |
| dbosctl | `v0.17.0` | 2026-12-15 | shared through 142 | `86b567267111` |

Rust `v0.6.0` is pre-production and has no public Conductor connector; it is
listed for awareness only. The tag `v0.6.0` commit
`d4bdb1a6024b79f86f298c023a8b490bb1e0515b` is from the public MIT
`dbos-inc/dbos-transact-rust` repository. dbosctl `v0.17.0` shares the same migration
trajectory as the SDKs and supports the full schema range through 142.

### Schema progression

The system database schema has advanced through the following generations:

| Schema | Go | Python | TypeScript |
|---|---|---|---|
| 123 | `v1.7.0` | `3.3.0` | `v5.3.0` |
| 125 | `v1.8.0` | `3.4.0` | `v5.4.0` |
| 130 | `v1.9.0` / `v1.10.0` | -- | -- |
| 131 | -- | `3.5.0` | `v5.5.0` |
| 132 | -- | -- | `v5.6.0` |
| 136 | -- | `3.7.0` | `v5.7.0` |
| 142 | `v1.11.0` | `3.8.0` | `v5.8.0` |

Java follows a separate path: `1.2.0` at schema 114, `1.3.0` at schema 125,
and `1.4.0` at schema 130.

### Why other generations are not separately supported

Relay tests the current generation as its primary engine. Today the live
cross-language fixtures run at 142, and unit schema-guard tests use synthetic
versions below, at, and above the boundary plus an unknown version.
Migration-path fixtures are now present for the SQLite cohorts at 123, 125,
and the `v1.10.0` schema-130 cohort (SQLite baseline 129, because migration 130
is PostgreSQL-only). They check that a database at one of those generations is
refused with the actionable diagnostic, upgraded with the SDK's system schema
migration command to 142, and then served. They are SQLite fixtures only;
PostgreSQL migration-path fixtures are not added, and the live PostgreSQL and
SQLite cells remain at 142. Schema 123 through 125 also remain served by the
previous Relay release line during the transition. Intermediate Python and
TypeScript generations between 130 and 142 are waypoints on the same upgrade
path.

For schemas newer than 142, Relay fails Direct mutations closed with HTTP 409
Conflict on HTTP routes, including retention PATCH and latest-version updates.
A refused update does not persist control-plane settings. The error message
states the observed schema version and the operation that was refused. Reads
remain available on any schema the client accepts. Liveness recovery also fails
closed for unsupported schemas and does not fall back to executor recovery.
Relay does not claim compatibility with a generation it has not tested, and
the guard prevents mutating an application database whose semantics Relay has
not tested.

A generation joins the primary set by moving the engine and adding fixtures,
not by widening a tolerance window. Java Direct would need its own decision.

## Why the Attached ceiling exists

All four SDKs removed the Conductor connector from the public package and moved
it into a proprietary enterprise package. The split first shipped for Go,
Python, and TypeScript on 2026-10-15, and for Java on 2026-11-12:

| SDK | First post-split release | Current release | Public package after the split |
|---|---|---|---|
| Go | `v1.7.0` | `v1.11.0` | `dbos/enterprise.go` loader only |
| Python | `3.3.0` | `3.8.0` | `dbos/_enterprise.py` loader only |
| TypeScript | `5.3.0` | `v5.8` | `dist/src/enterprise.js` loader only |
| Java | `1.3.0` (2026-11-12) | `1.4.0` (2026-12-01) | Conductor client moved to `dev.dbos:transact-enterprise`; protocol package removed |

The Python, npm, and Java enterprise packages publish under the DBOS Conductor
Software License: `dbos-enterprise` `3.8.0` on PyPI,
`@dbos-inc/dbos-enterprise` `5.7.0` on npm, and
`dev.dbos:transact-enterprise` `1.4.0` on Maven Central. The Go loader imports
`go.dbos.dev/dbos-enterprise-go`, which Relay also does not inspect. Relay
cannot test any of them, so it cannot promise that a post-split SDK connects to
Relay in Attached mode.

Java `1.2.0` is the last release whose public `dev.dbos:transact` artifact
carries the Conductor client and the
`transact/src/main/java/dev/dbos/transact/conductor/` tree. It is at system
database schema 114. Java `1.3.0` removed the Conductor client and the
`conductor.protocol` package from the public artifact and moved the client to
`dev.dbos:transact-enterprise`; it migrates schema 114 to 125. Java `1.4.0`
migrates to schema 130 and requires `dev.dbos:transact-enterprise` 1.4.0 for
Conductor. Java `1.2.0` is therefore the Attached ceiling, not the current
upstream release.

## Why Direct mode exists

The split removed the transport, not the durable state or the external client.
Every one of those releases still ships an MIT external client, `dbos.Client`
in Go and `DBOSClient` in Python and TypeScript, with workflow queries, enqueue,
send, cancel, resume, fork, rewind, queues, schedules, and application
versions. The current generation is schema 142, and the client verifies that
schema with migrations skipped instead of changing it. The Go SDK provides the
MIT `dbos/internals` seam that exposes
`SystemDatabase.ReenqueueForRecovery`. The SDK core runs the database-backed
scheduler in a launched application; the external client creates and manages
the schedule rows. Applications still at schema 123 through 125 share the same
database contract, and the previous Relay release line remains their path
during the transition.

Direct mode uses that client against the application's own database. It does
not need the connector, an enterprise package, or a vendor key. The
application still needs no code change; the operator supplies a database
connection and, for automatic recovery, a liveness signal.

## Evidence for the Attached ceiling

Every version claim below names the repository tag it comes from and the
package-registry upload date for the same version. Registry timestamps are UTC;
repository tag dates are the committer dates of the tagged commits.

### Go

* Tag `v1.6.0` in `dbos-inc/dbos-transact-golang`, commit
  `04337c15667adcdf5cc057be448ed9545d6f06d9`, tagged 2026-10-07. It is the last
  release whose published module contains `dbos/conductor.go` and
  `dbos/conductor_protocol.go`.
* Tag `v1.7.0`, commit `339705771d7e198c5bac9e213903820c0575e6c1`, published
  2026-10-15T17:53:57Z. Its module contains `dbos/enterprise.go` and no
  Conductor client; its migration list ends at 123.
* Tag `v1.8.0`, commit `f543516f2014d0c3d80a08dbe44fcc545c76a183`, published
  2026-10-28T01:25:24Z. Its migration list ends at 125.
* Tag `v1.9.0`, commit `de9ba0c2c80b`, published 2026-11-17T20:38:36Z. Schema
  130.
* Tag `v1.10.0`, commit `9f5de5dcc6f7`, published 2026-11-24T17:58:58Z. Schema
  130.
* Tag `v1.11.0`, commit `a3d4f8cbcf05`, published 2026-12-15T17:20:13Z. Schema
  142.

### Python

* Tag `3.2.0` in `dbos-inc/dbos-transact-py`, commit
  `d324156616281d7d4923bc60851617bdbb70ea5e`, tagged 2026-09-28. PyPI reports
  `dbos` `3.2.0` uploaded `2026-09-29T15:43:49`, and it is the last release
  whose wheel contains `dbos/_conductor/`.
* Tag `3.3.0`, commit `61426cb95bcd749dd18137b4eb483d02b9975d7d`, uploaded
  `2026-10-15T17:20:58Z`. Its wheel contains `dbos/_enterprise.py` and no
  Conductor client; its migration list ends at 123.
* Tag `3.4.0`, commit `718d06613d9b7dc4c935e098e4608b6745267760`, uploaded
  `2026-10-28T15:25:33Z`. Its migration list ends at 125.
* Tag `3.5.0`, commit `0e59afe872e5`, uploaded 2026-11-10. Schema 131.
* Tag `3.7.0`, commit `28192bd87ee8`, uploaded 2026-11-24. Schema 136.
* Tag `3.8.0`, commit `d4418f43ce30`, uploaded 2026-12-15. Schema 142.

### TypeScript

* Tag `v5.2` in `dbos-inc/dbos-transact-ts`, commit
  `3f36908f58fd8b3079cbf5372203c7a2d0ba06cc`, tagged 2026-09-29. The npm
  registry reports `@dbos-inc/dbos-sdk` `5.2.11` published
  `2026-09-29T15:48:15.957Z`, and it is the last stable release whose tarball
  contains `dist/src/conductor/`.
* Tag `v5.3`, commit `8643d389db64351f2acfce45e96e9747b4be8465`, published
  `2026-10-15T17:22:51Z`. Its tarball contains `dist/src/enterprise.js` and no
  Conductor client; its migration list ends at 123.
* Tag `v5.4`, commit `a70b65f93e5cf282014b7606a9db91b00231d753`, published
  `2026-10-28T15:30:11Z`. Its migration list ends at 125.
* Tag `v5.5`, commit `70449427899a`, published 2026-11-10. Schema 131.
* Tag `v5.7`, commit `7e6cf32fd95a`, published 2026-11-24. Schema 136.
* Tag `v5.8`, commit `fd0ab21592c4`, published 2026-12-15T16:42:47Z. Schema
  142.

### Java

* Tag `1.2.0` in `dbos-inc/dbos-transact-java`, commit
  `0f4fe187b20bd6f5f735d8f99d810aeb90b8314d`, tagged 2026-10-01. Maven Central
  uploaded the artifact at 2026-10-01T17:31:04Z. It carries
  `MINIMUM_SYSDB_VERSION` 111, a migration list ending at 114, and the full
  `transact/src/main/java/dev/dbos/transact/conductor/` tree with no enterprise
  package anywhere in the tree. It is the last release whose public artifact
  carries the Conductor client and protocol package.
* Tag `1.3.0`, commit `256fa72191960a9cefcdc2ac6208ca19f84a8d73`, tagged
  2026-11-12. Maven Central uploaded the artifact at 2026-11-12T22:56:16Z. Its
  release notes record that the Conductor client moved to
  `dev.dbos:transact-enterprise` under the DBOS Conductor Software License,
  that `dev.dbos.transact.conductor.Conductor` and the `conductor.protocol`
  package were removed, and that the migration list ends at 125.
* Tag `1.4.0`, commit `8b5587830cea7d32e685c457c5b252f99f9616b1`, tagged
  2026-12-01. Maven Central uploaded the artifact at 2026-12-01T01:44:50Z. Its
  migration list ends at 130, and Conductor requires
  `dev.dbos:transact-enterprise` 1.4.0.

### Protocol pins

The protocol facts in this wiki are pinned in the [provenance
ledger](../discovery/provenance.md), which records the repository, commit, and
confirmation date for each SDK source. Those pins bound what Relay's protocol
description was derived from. They are separate from the Attached ceiling,
which bounds what an application may run.

## Enforcement

The data-plane suite includes a hermetic SQLite test against the real client
and live PostgreSQL tests. The multi-SDK matrix extension follows.

* `tests/verifysdk/sdk_ceiling_test.go` reads the manifests of the sample
  applications in `examples/` and fails when a pinned Attached SDK version is
  above the ceiling recorded in this page. It reads files only, runs offline,
  and is part of `make test`.
* `go test ./tests/migration` decompresses the old-cohort SQLite fixtures and
  proves below-floor refusal, the SDK upgrade to 142, and a served workflow
  list. It runs offline against the pinned SDK and is part of `make test`.
* `make watch/java-connector` runs `scripts/watch-java-connector.py`, which
  clones the Java SDK and fails when the Conductor connector package has
  disappeared from the current ref compared with the recorded baseline. It
  needs network access, so it is not part of `make check`; run it on a schedule
  or before a release.
* The Direct mode tests run the real client against schema 142 and exercise
  read, control, schedule, and recovery without a connector. The cross-language
  suite runs Python `3.8.0` and TypeScript `v5.8` at schema 142 against
  PostgreSQL, and Python against SQLite without a server. Unit schema-guard
  tests use synthetic versions below, at, and above the boundary plus an
  unknown version. SQLite migration-path fixtures at 123, 125, and the
  `v1.10.0` schema-130 cohort verify refusal, upgrade through the SDK command,
  and served reads; PostgreSQL migration-path fixtures are not added.

## Renewing a boundary

For Attached mode:

1. Re-verify the upstream state: the newest tag of each SDK, the newest
   registry upload, and whether the connector is still in that published
   artefact.
2. Update this page, including the citations, and record the change in the
   [documentation log](../log.md).
3. Update the constants in `tests/verifysdk/sdk_ceiling_test.go` so the
   example pins are checked against the new bound.
4. Keep the Attached sample applications at or below the new bound, and move
   any example that crosses it to Direct mode with the matching schema. Confirm
   each still builds.
5. Record the new last-known-good commit and file count in
   `scripts/watch-java-connector.py` when the Java connector moves. The current
   baseline is Java `1.2.0` at commit
   `0f4fe187b20bd6f5f735d8f99d810aeb90b8314d`, with 63 files under the
   connector package.

For Direct mode:

1. Re-verify the schema version and client requirement of the current Go,
   Python, and TypeScript releases, and confirm that the external client is
   still MIT.
2. Move the engine pin to the current release, run the canary against the real
   client, and update the fixture set for the new generation.
3. Update the generation in this page and the constants in the Direct mode
   test.
4. Keep the legacy line for at least six months after the new generation
   ships, publish its sunset date in the release notes, and retire it only when
   its transition window closes.
