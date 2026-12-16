# Usage

How to run and operate Relay.

* [Quickstart](quickstart.md) - run Relay locally with Postgres
* [Migrating from Conductor](from-conductor.md) - move an application to Attached or Direct mode
* [Direct mode](direct.md) - run against the application system database with no connector
* [Declarative operations](declarative.md) - fleet configuration with relay.yaml, apply, and diff
* [Operations and migrations](operations.md) - schema migrations, rolling upgrades, and rollbacks
* [Doctor preflight](doctor.md) - read-only migration and production readiness checks
* [Rollback procedures](rollback.md) - control-plane migration rollback and Direct cutover recovery
* [Workflow retention](retention.md) - retention thresholds, global timeouts, and shared-database semantics
* [Autoscaling](autoscaling.md) - queue-driven executor recommendations for external scalers
* [Production hardening](hardening.md) - TLS termination and reverse proxy security
* [Conformance testing](conformance.md) - run the automated Conductor conformance test suite
* [Supported SDKs](supported-sdks.md) - the Attached mode ceiling, the Direct mode schema window, and the checks for each
* [Support](support.md) - community support, security reporting, and supported versions
* [Database access](access.md) - least-privilege roles and credentials for Direct mode application databases
* [Payload portability](portability.md) - stored serializers, external objects, and archiving boundaries
* [Unsupported surfaces](unsupported.md) - missing routes, executor-only operations, and enterprise gaps
* [Upgrading to schema generation 142](upgrading.md) - the operator journey for the application and Relay databases
