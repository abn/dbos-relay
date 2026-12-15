---
type: Log Entry
title: "Documented in Production hardening that configuring RELAY_TRUSTED_PROXY_CIDRS without RELAY_TRUSTED_PROXY_SECRET logs a startup warning because any source inside those prefixes can assert proxy identity headers."
description: "Documented in Production hardening that configuring RELAY_TRUSTED_PROXY_CIDRS without RELAY_TRUSTED_PROXY_SECRET logs a startup warning because any source inside those prefixes can assert proxy identity headers."
tags: [log, update]
kind: Update
status: stable
---

Documented in [Production hardening](../../usage/hardening.md) that configuring `RELAY_TRUSTED_PROXY_CIDRS` without `RELAY_TRUSTED_PROXY_SECRET` logs a startup warning because any source inside those prefixes can assert proxy identity headers.
