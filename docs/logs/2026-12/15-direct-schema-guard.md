---
type: Log Entry
title: "Fail closed on Direct mutations when the application schema is newer than the tested window."
description: "Fail closed on Direct mutations when the application schema is newer than the tested window."
tags: [log, update]
kind: Update
status: stable
---

Fail closed on Direct mutations when the application schema is newer than the
tested window (123–125) or its version cannot be confirmed. A shared
`SchemaCapture` type records the SDK's debug log (`current_version`,
`required_version`) and is used by both the dataplane client and the doctor.
The SDK client captures the version at construction; reads remain allowed on
any schema the client accepts. All Direct mutation paths (cancel, resume, fork,
rewind, delete, schedule changes, enqueue, send, recovery, retention) fail
closed with a typed `ErrUnsupportedSchema` sentinel when the schema is above
125 or unknown. The router maps the error to HTTP 409 Conflict through
`RouterErrorToModel`. Retention PATCH and latest-version handlers propagate
dispatch refusals, skip persisting control-plane settings, and record a failure
audit entry. Read-only Direct recovery checks schema eligibility before the
read-only gate, and the doctor reads the schema version from the client.
Updated docs: [direct.md](../../usage/direct.md),
[retention.md](../../usage/retention.md), [doctor.md](../../usage/doctor.md),
[supported-sdks.md](../../usage/supported-sdks.md),
[dataplane.md](../../architecture/dataplane.md).
