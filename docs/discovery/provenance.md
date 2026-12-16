---
type: Reference
order: 1
---

# Provenance ledger

Register of permitted public sources for Relay protocol and API specifications.
Fact-level citations are tracked in individual discovery documents.
No claim is derived from proprietary binaries or non-public materials.

| Fact | Where used | Source | Date confirmed |
| --- | --- | --- | --- |
| DBOS Transact Go SDK source | Wire protocol, types | https://github.com/dbos-inc/dbos-transact-golang commit fb3e33e0b4c3c709b9271eb935adce5eaf9386f5 (MIT) | 2026-09-30 |
| DBOS Transact Python SDK source | Wire protocol, recovery | https://github.com/dbos-inc/dbos-transact-py commit 2b93e1467a5464f817ef5d11aa5f10d3d2253761 (MIT) | 2026-09-30 |
| DBOS Transact TypeScript SDK source | Wire protocol, schema | https://github.com/dbos-inc/dbos-transact-ts commit 749a4d420127e97715bf1f5d8caabf496a40af0b (MIT) | 2026-09-30 |
| DBOS Transact Java SDK source | Wire protocol, union | https://github.com/dbos-inc/dbos-transact-java commit ecc2bda4deb57e3ba38c55cca150e95c99eb9d64 (MIT) | 2026-09-30 |
| Conductor OpenAPI 3.1 specification | HTTP API surface, schemas | https://cloud.dbos.dev/conductor/v2/openapi.json (SHA256: fdd309dd3ab30e3a6eca0478cdc1231f21158b349d1fa96fbb18ebaa65385f05) | 2026-10-11 |
| Conductor OpenAPI 3.0 specification | HTTP API surface, schemas | https://cloud.dbos.dev/conductor/v2/openapi-3.0.json (SHA256: 15372633f0c26b3ab6c26942d5f3e0bdff955abfae6569249fee7b6cd5882ff6) | 2026-10-11 |
| dbosctl client source & license | CLI behavior, REST endpoints, MIT license | https://github.com/dbos-inc/dbos-ctl commit 86b567267111 (MIT) | 2026-12-15 |
| DBOS Transact Rust SDK source | Pre-production, schema 125 | https://github.com/dbos-inc/dbos-transact-rust commit d4bdb1a6024b79f86f298c023a8b490bb1e0515b (MIT) | 2026-12-15 |
| DBOS public documentation | Architecture, recovery semantics | https://docs.dbos.dev/ | 2026-09-08 |
| Argus dashboard UI package | Dashboard components | https://github.com/tmarkovski/dbos-argus commit 66ae6da2a7679dfaf8c332cbec8ffa5d31af4314 (MIT) | 2026-09-30 |
| API key format & prefix | Key generation, lookup, and hash verification | dbosctl auth, dbos-transact-ts conductor client | 2026-09-08 |
| Unauthenticated public OpenAPI access | API spec serving | HTTP 200 without auth or license click-through from cloud.dbos.dev | 2026-09-30 |
| Workflow cancellation & resume SQL semantics | Architecture dataplane | https://github.com/dbos-inc/dbos-transact-golang commit fb3e33e0b4c3c709b9271eb935adce5eaf9386f5 (dbos/internal/sysdb/system_database.go) | 2026-09-30 |
| Out-of-line workflow payload tables and client schema floors | Architecture dataplane, ADR 0013 | https://github.com/dbos-inc/dbos-transact-golang v1.3.0 commit ab56911fdd78552e1e7fe648cff7c831a1e760c8, v1.4.0 commit 5387dd34db00b1762a2367ab4bf1de935afa09f7, v1.5.0 commit 7e9d7c1658ae45ddfe068315a48fe8dc509d7752 (dbos/internal/sysdb/system_database.go, dbos/dbos.go) | 2026-10-01 |
| Go SDK v1.11.0 release evidence | Supported SDKs, schema 142, ADR 0017 | https://github.com/dbos-inc/dbos-transact-golang/releases/tag/v1.11.0, commit a3d4f8cbcf057b0bc3171aa51539725c8bdc0583 | 2026-12-16 |
| Go SDK v1.7.0 migration fixture source | tests/migration SQLite 123 fixture | https://github.com/dbos-inc/dbos-transact-golang v1.7.0 commit 339705771d7e198c5bac9e213903820c0575e6c1 (MIT; dbos/internal/sysdb/sqlite_migrations.go SQLite migration list ends at 123) | 2026-12-16 |
| Go SDK v1.8.0 migration fixture source | tests/migration SQLite 125 fixture | https://github.com/dbos-inc/dbos-transact-golang v1.8.0 commit f543516f2014d0c3d80a08dbe44fcc545c76a183 (MIT; dbos/internal/sysdb/sqlite_migrations.go SQLite migration list ends at 125) | 2026-12-16 |
| Go SDK v1.10.0 migration fixture source | tests/migration schema-130 cohort fixture | https://github.com/dbos-inc/dbos-transact-golang v1.10.0 commit 9f5de5dcc6f7c31532933a12e29266e224dcb676 (MIT; dbos/internal/sysdb/sqlite_migrations.go SQLite migration list ends at 129, migration 130 is the PostgreSQL send_message/search_path migration in dbos/internal/sysdb/migrations/130_update_send_message.sql and 130_set_send_message_search_path.sql) | 2026-12-16 |
| Direct engine schema requirement (schema 142) | ADR 0017, Direct mode, Data-plane architecture | https://github.com/dbos-inc/dbos-transact-golang v1.11.0 commit a3d4f8cbcf057b0bc3171aa51539725c8bdc0583 (dbos/internal/sysdb/system_database.go migration list ends at 142; dbos/dbos.go NewClient sets SkipMigrations) | 2026-12-16 |
| Python SDK 3.8.0 release evidence | Supported SDKs, schema 142 | https://github.com/dbos-inc/dbos-transact-py/releases/tag/3.8.0, commit d4418f43ce30 | 2026-12-15 |
| TypeScript SDK v5.8 release evidence | Supported SDKs, schema 142 | https://github.com/dbos-inc/dbos-transact-ts/releases/tag/v5.8, commit fd0ab21592c4 | 2026-12-15 |
| Java SDK 1.4.0 release evidence | Supported SDKs, schema 130 | https://github.com/dbos-inc/dbos-transact-java/releases/tag/1.4.0, commit 8b5587830cea | 2026-12-15 |
| dbosctl v0.17.0 release evidence | CLI version pin | https://github.com/dbos-inc/dbos-ctl/releases/tag/v0.17.0, commit 86b567267111 | 2026-12-15 |
