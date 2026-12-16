# OpenAPI specification provenance

Provenance record for the OpenAPI contract documents under `api/spec/`.

## Sources and checksums

The documents derive from the upstream Conductor OpenAPI contract listed
below and are extended locally by Relay (see [Local extensions](#local-extensions)).
The baseline checksums identify the upstream documents as fetched. They no
longer match the committed files, which carry the Relay extensions.

| File | Fetch URL | OpenAPI version | Upstream baseline SHA256 |
| --- | --- | --- | --- |
| `openapi.json` | `https://cloud.dbos.dev/conductor/v2/openapi.json` | 3.1.0 | `fdd309dd3ab30e3a6eca0478cdc1231f21158b349d1fa96fbb18ebaa65385f05` |
| `openapi-3.0.json` | `https://cloud.dbos.dev/conductor/v2/openapi-3.0.json` | 3.0.3 | `15372633f0c26b3ab6c26942d5f3e0bdff955abfae6569249fee7b6cd5882ff6` |

## Acquisition record

- **Fetch date**: 2026-10-11
- **Authentication**: None required. Both endpoints responded with HTTP 200 OK to unauthenticated GET requests.
- **Terms and licensing**: Publicly accessible without click-through agreement, login wall, or proprietary license restriction.
- **Clean-room verification**: Confirms permitted public source status per [the clean-room rules](../../docs/contribution/clean-room.md).
- **Redistribution and licensing**: Documented in [ADR 0010](../../docs/adr/0010-openapi-redistribution.md) and [NOTICE](../../NOTICE). Third-party material included for interface compatibility; excluded from Relay's MIT license grant.

## Local extensions

Relay's own API contract is authoritative for Relay's behaviour
([ADR 0016](../../docs/adr/0016-relay-owned-api-contract.md)). The committed
documents are the upstream baseline plus Relay extensions derived from the
public DBOS Transact Go v1.11 client: an optional `queuePartitionKey` on the
resume request bodies, durable-object identity (`objectName`, `objectId`) on
`Workflow` and `Schedule`, `queueName` and `queuePartitionKey` on `Schedule`,
and `SUSPENDED` among the known workflow statuses. The upstream material stays
third-party and is redistributed under [ADR 0010](../../docs/adr/0010-openapi-redistribution.md);
the Relay additions are Relay's own interface description.

| File | Current SHA256 |
| --- | --- |
| `openapi.json` | `6e29f7cd7466bc4fe523e5d49b75499c16b81bc70eeefaa0f2e7740dcd3b999b` |
| `openapi-3.0.json` | `fa9a6e3ae6922956593e559f7a18b64f4937e3606c71924495a5c17bd0bfdeea` |
