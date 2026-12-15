---
type: Log Entry
title: "Added the cross-language Direct mode suite in tests/direct. It runs the official Python 3.4.0 and TypeScript 5.4.0 SDKs against PostgreSQL, then asserts status, output, steps, recovery, and cancel through Relay's Direct client. A Python SQLite case runs without a server. The fixtures use portable JSON so the Go client can decode cross-language payloads. Added make test/direct and wired the suite into the PostgreSQL test job. Updated Multi-SDK verification, Supported SDKs, and Direct mode."
description: "Added the cross-language Direct mode suite in tests/direct. It runs the official Python 3.4.0 and TypeScript 5.4.0 SDKs against PostgreSQL, then asserts status, output, steps, recovery, and cancel through Relay's Direct client. A Python SQLite case runs without a server. The fixtures use portable JSON so the Go client can decode cross-language payloads. Added make test/direct and wired the suite into the PostgreSQL test job. Updated Multi-SDK verification, Supported SDKs, and Direct mode."
tags: [log, creation]
kind: Creation
status: stable
---

Added the cross-language Direct mode suite in `tests/direct`. It runs the official Python `3.4.0` and TypeScript `5.4.0` SDKs against PostgreSQL, then asserts status, output, steps, recovery, and cancel through Relay's Direct client. A Python SQLite case runs without a server. The fixtures use portable JSON so the Go client can decode cross-language payloads. Added `make test/direct` and wired the suite into the PostgreSQL test job. Updated [Multi-SDK verification](../../testing/verify-sdk.md), [Supported SDKs](../../usage/supported-sdks.md), and [Direct mode](../../usage/direct.md).
