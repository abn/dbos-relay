---
type: Log Entry
title: "Raise application name limit to 256 characters in API validation and Relay store migrations."
description: "Raise application name limit to 256 characters in API validation and Relay store migrations."
tags: [log, update]
kind: Update
status: stable
---

Raised the application name limit to 256 characters across Relay's
validation and store constraints. API validation in `internal/api/apps.go`
was tightened from 3-30 to 3-256 (`appNameRegex` and the error message).
Relay store constraints were widened from 255 to 256: PostgreSQL via the
character-set and length check `name ~ '^[a-z0-9-_]+$' AND char_length(name)
BETWEEN 3 AND 256` in migration 0010 (PostgreSQL rejects regexp repetition
counts above 255), SQLite via the rebuilt `length(name) <= 256` applications
table in migration 0010 (preserving all referencing child rows). Rolling
back across 0010 is refused before the down migration runs when any
application name exceeds 255 characters, leaving the schema clean at
version 10 with rows intact. The declarative validator already accepted
3-256 and was kept consistent. Updated `docs/discovery/rest-surface.md`
(identifier section and item 9), `docs/usage/declarative.md`, and added
tests proving the boundaries, child-row survival on SQLite, and the clean
rollback refusal on SQLite and PostgreSQL.
