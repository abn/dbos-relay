---
type: Log Entry
title: "Corrected the resume SQL status predicate to status NOT IN ('SUCCESS', 'ERROR') in Data plane, aligned with the Go, Python, and TypeScript implementations, and documented the durable sleep and message receive cancellation semantics across SDKs."
description: "Corrected the resume SQL status predicate to status NOT IN ('SUCCESS', 'ERROR') in Data plane, aligned with the Go, Python, and TypeScript implementations, and documented the durable sleep and message receive cancellation semantics across SDKs."
tags: [log, update, correction]
kind: Update
status: stable
---

Corrected the resume SQL status predicate to `status NOT IN ('SUCCESS', 'ERROR')` in [Data plane](../../architecture/dataplane.md), aligned with the Go, Python, and TypeScript implementations, and documented the durable sleep and message receive cancellation semantics across SDKs.
