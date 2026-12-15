---
type: Decision
title: ADR 0016 - Relay-owned API contract and capability intake
description: Make Relay's own API and architecture authoritative, with upstream releases treated as capability inputs rather than a parity contract.
order: 16
status: accepted
---

# ADR 0016 - Relay-owned API contract and capability intake

## Status

Accepted.

## Context

[ADR 0014](0014-connector-optional-positioning.md) withdraws the drop-in
promise for post-split SDK releases. [ADR 0015](0015-direct-mode-system-database.md)
makes Direct mode a first-class integration through the MIT Go client and the
application system database.

Those decisions remove the assumption that Relay should mirror the Conductor
control plane. The connector moved into proprietary packages, the proprietary
server and console are outside Relay's permitted sources, and the public HTTP
specification is not a contract Relay controls. It can change, lag the vendor's
implementation, or become unavailable to the project. Building roadmap
commitments around every upstream operation would make Relay's priorities
depend on an opaque surface and on features that often exist only behind
proprietary runtime packages.

The durable upstream surfaces for Relay are the MIT external client and the
public system database migrations. Upstream releases and public documentation
remain useful signals of what operators want from durable workflow tooling.
Relay should learn from those capabilities and implement the valuable ones
inside Relay's own primitives: the control-plane store, the Direct data plane,
the probe and operator liveness path, declarative configuration, the console,
and audit logging.

## Decision

Relay's own API contract is authoritative for Relay's behaviour.

The rules are:

1. **Relay owns its API surface.** Relay's HTTP routes, request and response
   schemas, extension endpoints, error model, and documentation are defined by
   Relay's code, tests, and published contract. Relay-specific needs do not
   need to be reshaped to look like a Conductor operation. Where the served
   specification is currently based on a vendored Conductor document, the
   Relay-owned additions and divergences are explicit, and a Relay-owned
   specification is the direction of travel.
2. **Conductor compatibility is a bounded layer.** Conductor-shaped HTTP
   operations and the executor WebSocket protocol remain compatibility
   surfaces for supported Attached SDKs and existing clients such as
   `dbosctl`. They are not a checklist to complete. An upstream operation that
   does not serve a Relay capability is declined, left unsupported with a clear
   problem response, or recorded as a gap rather than implemented for parity.
3. **Upstream releases are capability inputs.** Public DBOS releases, public
   documentation, MIT SDK sources, and public migrations are reviewed for
   capabilities that improve Relay. A capability is adopted only when it
   improves operator experience, safety, observability, or recovery without
   depending on a proprietary package or on undocumented upstream behaviour.
   It is then implemented within Relay's primitives and architecture, not
   copied as a parallel control-plane model.
4. **The Direct contract stays primary.** For Direct mode, the MIT external
   client API and the public system database schema are the upstream contract,
   as recorded in [ADR 0015](0015-direct-mode-system-database.md). Client and
   schema changes take priority over HTTP endpoint additions when reviewing
   upstream releases.
5. **Clean-room provenance is unchanged.** Capabilities are derived only from
   the permitted sources in the [clean-room rules](../contribution/clean-room.md).
   Proprietary images, connector packages, enterprise packages, hosted
   console behaviour, and traffic captures are never inspected, tested, or
   used as an oracle. Missing public evidence is recorded as a gap, not
   guessed.
6. **Compatibility decisions are explicit.** Existing clients keep a working
   compatibility subset. Divergence, unsupported operations, and Relay
   extensions are documented and return deliberate responses. No operation is
   silently approximated.

A feature proposal states the operator problem it solves, the Relay primitives
it uses, and whether it changes Relay's API contract. Upstream parity alone is
not a justification.

## Consequences

- Relay competes on operator experience, safety, observability, workflow
  management, declarative operations, and recovery rather than on matching the
  vendor's feature list.
- Upstream capability reviews produce product decisions: adopt, adapt, decline,
  or record as a gap. The parity inventory becomes an evidence and gap record,
  not a roadmap of every upstream route.
- Relay's own API, extension endpoints, and console can evolve for Relay users
  without waiting for an upstream equivalent. Schema and compatibility changes
  stay versioned and documented.
- Some Conductor HTTP operations remain intentionally unsupported, especially
  those tied to proprietary enterprise runtime features, cloud billing, or
  hosted console state. They fail explicitly and are documented.
- Roadmap items driven by the MIT client and system database, such as schema
  generation support, suspended workflow semantics, safe retention, schedule
  ownership, and liveness, take precedence over control-plane feature parity.
- The project accepts the cost of maintaining its own API contract and
  compatibility subset, while keeping the clean-room boundary intact.

## Alternatives considered

1. **Track Conductor HTTP parity operation by operation.** Rejected. The
   surface is not controlled by Relay, can change or become opaque, and many
   operations depend on proprietary runtime features Relay cannot inspect or
   test.
2. **Ignore upstream releases entirely.** Rejected. Upstream capabilities
   reveal real operator needs, and the MIT client and schema changes directly
   affect Direct mode support. They are inputs, not commands.
3. **Replace the compatibility surface immediately with a Relay-only API.**
   Rejected as an immediate step. Existing supported Attached deployments and
   core `dbosctl` workflows still need the compatibility layer. Relay-owned
   API design grows alongside it and replaces parity only where Relay users
   benefit.
