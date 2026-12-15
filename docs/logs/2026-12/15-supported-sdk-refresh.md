---
type: Log Entry
title: "Refresh supported SDK release evidence and provenance pins."
description: "Refresh supported SDK release evidence and provenance pins."
tags: [log, update]
kind: Update
status: stable
---

Refreshed [Supported SDKs](../../usage/supported-sdks.md) with the latest upstream release evidence as of 2026-12-15: Go `v1.11.0` (schema 142), Python `3.8.0` (schema 142), TypeScript `v5.8` (schema 142), Java `1.4.0` (schema 130), and dbosctl `v0.17.0`. Added a new "Latest upstream releases" section with a current-release table, a schema progression table, and an explanation of why schemas 130+ are not yet claimed. Updated the "Why the Attached ceiling exists" table to reflect current releases. Updated [provenance ledger](../../discovery/provenance.md) with the new OpenAPI hashes and dates from `api/spec/PROVENANCE.md` (fetched 2026-10-11), and added release evidence pins for all refreshed SDKs. Relay's Attached ceilings and Direct tested window remain unchanged.
