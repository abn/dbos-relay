---
type: Log Entry
title: "Expose schema-142 resume partition keys and durable-object fields"
description: "Add queuePartitionKey to the resume request bodies, map durable-object identity and schedule queue identity from the public v1.11 client, and list SUSPENDED among known workflow statuses. Update both vendored specifications, regenerate the REST types, and document the mapping."
tags: [log, update]
kind: Update
status: stable
---

Added `queuePartitionKey` to `ResumeWorkflowInputBody` and `BulkResumeInputBody` in both vendored OpenAPI documents and regenerated `internal/api/gen/api.gen.go`. Relay forwards it as a `ResumeWorkflowRequest` extension grounded in the public Go v1.11 client `WithResumeQueuePartitionKey` API (`dbos/workflow.go`). Direct mode passes it to the client, and an absent value keeps each workflow's own queue and partition key.

Mapped `WorkflowStatus.ObjectName` and `ObjectID` and `WorkflowSchedule.ObjectName`, `ObjectID`, and `QueuePartitionKey` from the public v1.11 client into the protocol bodies and REST models. The `Workflow` and `Schedule` schemas now expose the matching properties, and `Workflow.status` lists `SUSPENDED` among known values while staying a non-enforced enum. `ShardKey` remains unmapped because sharding stays fail-closed.

Updated [Wire to REST mapping](../../protocol/wire-to-rest.md) and [Direct mode](../../usage/direct.md), and covered the changes with protocol golden round trips, API handler and schema tests, and an embedded SQLite test that proves a resume partition key lands on the workflow row and is preserved when a later resume omits it.
