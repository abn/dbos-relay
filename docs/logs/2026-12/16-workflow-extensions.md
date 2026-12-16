---
type: Log Entry
title: "Add workflow attribute update and bulk rewind extensions"
description: "Add Relay workflow attribute update and bulk rewind extension endpoints."
tags: [log, update]
kind: Update
status: stable
---

Added two Relay extension routes backed by the official MIT Go v1.11 client through the Direct/Hybrid data plane: `PUT /v2/orgs/{orgName}/apps/{appName}/workflows/{workflowId}/attributes` and `POST /v2/orgs/{orgName}/apps/{appName}/workflows/bulk-rewind`.

Attribute updates call `dbos.SetWorkflowAttributes`, with `dbos.WithMergeAttributes` for a shallow merge, treat an explicit `null` or an empty object as a clear, reject a missing field, and preserve JSON numbers exactly. Bulk rewind calls `internals.Runtime.RewindWorkflows(internals.RewindWorkflowsInput)`, which the SDK documents as all or nothing, with `startStep` defaulting to 0 for every workflow and optional application version, queue, and partition overrides.

Both routes require read-write mode, refuse Attached mode with 501, and keep the schema guard, sharding refusal, and archive policy unchanged. Non-object request bodies are rejected, a missing workflow maps to 404, and a workflow state refusal maps to 409 instead of a generic 503. Audit entries use the new `workflow.attributes` and `workflow.bulk_rewind` operations, including for invalid requests. Documented in [Direct mode](../../usage/direct.md), the [Relay API contract](../../design/relay-api-contract.md), and the [REST surface inventory](../../discovery/rest-surface.md), with handler, router, manager, and embedded SQLite tests.
