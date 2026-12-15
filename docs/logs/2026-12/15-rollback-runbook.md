---
type: Log Entry
title: "Add a tested rollback runbook with captured embedded SQLite migration output and Direct cutover boundaries."
description: "Add a tested rollback runbook with captured embedded SQLite migration output and Direct cutover boundaries."
tags: [log, creation]
kind: Creation
status: stable
---

Added [Rollback procedures](../../usage/rollback.md), a tested runbook for
control-plane migration rollback and Direct cutover recovery. The page
captures real embedded SQLite migration output (apply, roll back, re-apply)
and labels operator-only restore steps that Relay cannot verify. Updates the
usage index, root index, and cross-links from operations and from-conductor.
