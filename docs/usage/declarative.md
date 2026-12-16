---
type: HowTo
title: Declarative operations
description: Fleet configuration using relay.yaml, relay diff, and relay apply.
order: 4
status: draft
---

# Declarative operations

Relay supports declarative fleet management through YAML manifests (`relay.yaml`).
The declarative workflow enables automated, reproducible provisioning of organisations,
domain claims, applications, alerting rules, and API keys. Data-plane connections are declared in the
same manifest and registered by `relay serve` at startup.

## Manifest format

A `relay.yaml` file specifies the desired state for a Relay instance:

```yaml
version: "1"

organisation: "production"

domain_claims:
  - domain: "example.org"
  - domain: "sub.example.org"

applications:
  - name: "order-service"
    description: "Order fulfillment service"
    stuck_sla_secs: 900
    executor_timeout_secs: 60
  - name: "payment-gateway"
    description: "Payment processing"
    stuck_sla_secs: 600

alert_rules:
  - app: "order-service"
    rule_type: "UnresponsiveApplication"
    receiving_app: "order-service"
    min_interval_secs: 60
    metadata:
      destinations:
        - type: "slack"
          url: "https://hooks.slack.com/services/..."
  - app: "order-service"
    rule_type: "SlowQueue"
    min_interval_secs: 300
    metadata:
      threshold: 3

data_plane:
  # Sensitive database credentials use environment variable expansion or secret file indirection
  order-service:
    connection_url: "${ORDER_SERVICE_DB_URL}"
    integration: "direct"
    mode: "read-write"
    statement_timeout_secs: 10
    max_connections: 5

  payment-gateway:
    connection_string_from:
      env: "PAYMENT_DB_URL"
      # Or secret file:
      # file: "/var/run/secrets/db_url"
    integration: "hybrid"
    mode: "read"
    statement_timeout_secs: 10
    max_connections: 5
```

## Schema reference

The declarative manifest schema supports the following fields:

* `version`: Schema version string (currently `"1"`).
* `organisation`: The target organisation name.
* `domain_claims`: List of organisation domain claims:
  * `domain`: Bare domain name (required). Values are trimmed and lowercased before validation. Domains must contain a dot and must not include whitespace, a scheme, a path, or `@`. Duplicate domains in one manifest are rejected.
  * Domain claims do not have a role field. Claim enrollment always assigns the viewer role.
  * Omitting `domain_claims` or leaving it empty means no claims are desired, so `relay apply` deletes all existing claims for the manifest organisation.
* `applications`: List of application definitions:
  * `name`: Unique application name (required). Must be 3 to 256 characters,
    containing only lowercase alphanumeric characters, dashes, and underscores.
  * `description`: Freeform text description.
  * `stuck_sla_secs`: SLA threshold in seconds for alerting on stuck workflows.
  * `executor_timeout_secs`: Liveness timeout in seconds before an executor is declared dead.
* `alert_rules`: List of alerting rule specifications:
  * `app`: Target application name.
  * `rule_type`: Rule classifier (`WorkflowFailure`, `SlowQueue`, `UnresponsiveApplication`).
  * `receiving_app`: Application handling notification dispatch.
  * `min_interval_secs`: Notification rate limit interval in seconds.
  * `metadata`: Type-specific configuration dictionary (e.g. destinations, thresholds).
* `data_plane`: Map of application names to data-plane configurations:
  * `connection_url`: Database URL with optional `${ENV_VAR}` expansion.
  * `connection_string_from`: Secret source indirection with `env` or `file`.
  * `integration`: How Relay reaches the application. `hybrid` (default) prefers a live executor and falls back to the database; `direct` prefers the database and uses a live executor only for operations the database cannot serve; `attached` ignores the database.
  * `mode`: Access mode (`read` or `read-write`, defaults to `read`). Read-write is required for lifecycle mutations, schedule changes, and recovery.
  * `statement_timeout_secs`: Statement execution timeout.
  * `max_connections`: Connection pool size.
  * `allow_unverified_delete`: Permits explicit delete and row-deleting retention when archive and external-object state cannot be verified through the public client. Defaults to `false`; enable it only after confirming the application has no `archive_pending` rows or external objects. The v1.11 delete does not touch external objects or stores, so verify their cleanup with the application's tooling. See [Direct mode](direct.md) and [Workflow retention](retention.md).

`relay apply` does not register data-plane connections. Start Relay with
`RELAY_CONFIG` pointing at the manifest so the server registers each non-Attached
entry and verifies the application schema. If the manifest cannot be loaded or
applied, including when a desired domain is already claimed by another
organisation, startup fails instead of leaving a running server with incomplete
configuration. Data-plane client initialization failures remain non-fatal:
Relay logs `failed eager data-plane client initialization`, keeps the
application configured, and retries after a short backoff.

## Secret indirection

Never commit raw database credentials in `relay.yaml`. Relay provides two mechanisms for credential indirection:
1. Environment variable expansion in `connection_url`: `${DB_URL}` is resolved from the environment at startup.
2. The `connection_string_from` object: configure `env` with the name of an environment variable or `file` with the absolute path to a secret file.

See `examples/relay.yaml` for a reference configuration.

## Reviewing changes with diff

The `relay diff` command compares the local manifest against the current Relay store
and prints a reconciliation plan without modifying the database:

```bash
relay diff -f relay.yaml --database-url "$RELAY_DATABASE_URL"
```

Flags:
* `-f, --file`: Path to `relay.yaml` manifest file (required).
* `--database-url`: PostgreSQL database URL (defaults to `RELAY_DATABASE_URL` environment variable).

Sample output:

```text
  [UNCHANGED] Organisation (production)
+ [CREATE] Application (order-service)
+ [CREATE] AlertRule (order-service/UnresponsiveApplication)
+ [CREATE] AlertRule (order-service/SlowQueue)
+ [CREATE] DomainClaim (example.org)
+ [CREATE] DomainClaim (sub.example.org)
  [UNCHANGED] DataPlane (order-service): mode=read
Plan: 5 to create, 0 to delete, 2 unchanged.
```

For `domain_claims`, the diff reports `CREATE`, `UNCHANGED`, and `DELETE` items
against the configured organisation's current claims. If the organisation does
not exist yet, desired claims are shown as `CREATE` with an "organisation not yet
created" detail. A desired domain already owned by another organisation is
reported as a conflict error before any mutation.

## Applying configuration

The `relay apply` command reconciles the store to match the manifest:

```bash
relay apply -f relay.yaml --database-url "$RELAY_DATABASE_URL" --env-out deploy/.env
```

Flags:
* `-f, --file`: Path to `relay.yaml` configuration file (required).
* `--database-url`: PostgreSQL database URL (defaults to `RELAY_DATABASE_URL` environment variable).
* `--env-out`: Optional path to write generated environment variables (e.g. `RELAY_API_KEY`).

Actions performed during apply:
1. Creates the organisation if it does not already exist.
2. Creates any missing applications. Existing applications remain unchanged.
3. Configures alerting rules for each application.
4. Reconciles domain claims inside the transaction: creates missing desired claims, keeps existing desired claims, and deletes claims for this organisation that are no longer declared. If a desired domain is already claimed by another organisation, apply fails with an error and rolls back the transaction.
5. Mints a default conductor API key (`default-conductor-key`) when applications are created.
6. If `--env-out` is specified, writes the generated keys to the target environment file. As a security safeguard, `relay apply` inspects git repositories and refuses to write secrets to an unignored path (`refusing to write secrets to unignored path ... inside git repository`).
7. Reports a summary of changes applied.

Data-plane entries are declared for `relay serve`, not applied by this command. See
[Direct mode](direct.md) for the runtime behavior.

## Provisioning identity directly

Operators can bootstrap organisation domain claims and member roles without an
OAuth-authenticated API call by using the direct database commands. They follow
the same `--database-url`, `--embedded`, and `RELAY_DATABASE_URL` resolution as
`relay apikey create`.

```bash
# Create the organisation if needed and claim a domain
relay domain-claim add --org example --domain example.org

# List and remove claims
relay domain-claim list --org example
relay domain-claim remove --org example --domain example.org

# Grant or update a role for an existing user
relay member grant --org example --user alice --role admin
```

`domain-claim add` applies the same trim, lowercase, and validation rules as the
manifest and creates the organisation when it is missing. `domain-claim remove`
and `domain-claim list` require an existing organisation. `member grant` is
fail-closed: the organisation and user must already exist, and the role must be
available to the organisation, including built-in global roles. Granting a role
to an existing member updates that member's role.
