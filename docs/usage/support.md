---
type: Reference
title: Support
description: Community support channels, security reporting, and where the supported versions are recorded.
order: 13
status: draft
---

# Support

Relay is community-supported software. Support is best effort, with no SLA and
no guaranteed response time. There is no paid support tier, and an issue is not
a promise that a fix will ship. The project is MIT licensed and comes with no
warranty.

The public repository at https://github.com/abn/dbos-relay is the support
channel.

## Asking a question or reporting a bug

Open an issue in the public repository. A useful report includes:

- the output of `relay version`;
- the integration mode (Attached, Direct, or Hybrid) and, for Direct mode, the
  application schema generation;
- the SDK language and version of the application;
- the `relay doctor` report, when the deployment can run it;
- the relevant server log lines.

Redact database URLs, API keys, `RELAY_INTERNAL_SECRET`, and customer data from
logs, screenshots, and manifests before posting them.

## Reporting a security problem

Report security problems through the public repository rather than in a public
bug report with exploit details. Prefer GitHub's private vulnerability
reporting if it is enabled for the repository. If it is not, open a minimal
issue that asks for a private contact channel and contains no exploit details,
credentials, or customer data.

No response time or disclosure timeline is promised, and there is no bug
bounty. [Production hardening](hardening.md) covers the deployment-side
security configuration.

## Supported versions

The exact SDK and schema boundaries, with their evidence, are in
[Supported SDKs](supported-sdks.md). In summary:

- Attached mode is supported up to the last SDK release that still ships the
  public Conductor connector: Go `v1.6.0`, Python `3.2.0`, TypeScript `5.2.11`,
  and Java `1.2.0`. The ceiling is an upper bound, not a recommendation.
- Direct mode is built for the current system database schema generation, 142
  (Go `v1.11.0`, Python `3.8.0`, TypeScript `v5.8`). Applications at schema 123
  through 125 stay on the previous Relay release line during the transition,
  and schema 130 plus intermediate generations are migration targets.
  [ADR 0017](../adr/0017-direct-schema-generation-policy.md) records the
  policy.
- PostgreSQL and SQLite are the tested application system databases for Direct
  mode. SQLite-compatible engines such as Turso use the client's SQLite driver
  but are not covered by Relay's tests.
- Java is supported in Attached mode only. Direct mode does not claim the
  post-split Java releases.

Relay is developed as a single current release line. The previous Relay
release line is the supported path for the schema 123 through 125 transition
for at least six months after this release, receives fixes rather than
features, and has its sunset date in the release notes. No other long-term
support line is documented.

## Reference deployment and cost

[Running Relay](from-conductor.md#running-relay) describes the reference
shape: Relay plus a PostgreSQL control-plane database, more than one Relay
instance behind a TLS reverse proxy when the control plane must survive a node
loss, a probe beside each Direct application that needs automatic recovery,
monitoring and on-call, and tested restores. Embedded SQLite is a single-node
option, not the high-availability reference.

Size the deployment against the number of applications, executors, retained
workflows, and the recovery target you require. The project does not publish an
infrastructure or team cost estimate.

## Related

- [Database access](access.md) for Direct mode roles and credentials.
- [Operations and migrations](operations.md) for upgrades and rollbacks.
- [Rollback procedures](rollback.md) for the tested control-plane rollback.
- [Doctor preflight](doctor.md) for the read-only readiness checks.
