---
type: Log Entry
title: "Widened the out-of-line payload gap to the Go SDK. ADR 0013 records that migration 109_create_workflow_payload_tables (commit ed914c4, \"Workflow payload tables\", #470) first released in Go SDK v1.4.0, so applications at v1.4.0 and above store workflow inputs and outputs out of line, confirmed by the DBOS September 2026 release post. Data plane now names Go at v1.4.0 and above alongside TypeScript and Python, and the supported window recorded in Supported SDKs permits Go up to v1.6.0 while the pinned client stays at v1.3.0."
description: "Widened the out-of-line payload gap to the Go SDK. ADR 0013 records that migration 109_create_workflow_payload_tables (commit ed914c4, \"Workflow payload tables\", #470) first released in Go SDK v1.4.0, so applications at v1.4.0 and above store workflow inputs and outputs out of line, confirmed by the DBOS September 2026 release post. Data plane now names Go at v1.4.0 and above alongside TypeScript and Python, and the supported window recorded in Supported SDKs permits Go up to v1.6.0 while the pinned client stays at v1.3.0."
tags: [log, update]
kind: Update
status: stable
---

Widened the out-of-line payload gap to the Go SDK. [ADR 0013](../../adr/0013-out-of-line-workflow-payloads.md) records that migration `109_create_workflow_payload_tables` (commit `ed914c4`, "Workflow payload tables", #470) first released in Go SDK v1.4.0, so applications at v1.4.0 and above store workflow inputs and outputs out of line, confirmed by the DBOS September 2026 release post. [Data plane](../../architecture/dataplane.md) now names Go at v1.4.0 and above alongside TypeScript and Python, and the supported window recorded in [Supported SDKs](../../usage/supported-sdks.md) permits Go up to v1.6.0 while the pinned client stays at v1.3.0.
