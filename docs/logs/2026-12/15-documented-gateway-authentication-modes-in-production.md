---
type: Log Entry
title: "Documented gateway authentication modes in Production hardening and the OIDC test stack README. Deployments can pass through the original bearer or ID token with a matching RELAY_OIDC_AUDIENCE, or enable trusted proxy identity headers with RELAY_TRUSTED_PROXY_CIDRS and an optional RELAY_TRUSTED_PROXY_SECRET. Proxy-forwarded email is treated as verified for domain-claim enrollment, gateways must strip client-supplied identity headers, and direct client access to Relay must be blocked."
description: "Documented gateway authentication modes in Production hardening and the OIDC test stack README. Deployments can pass through the original bearer or ID token with a matching RELAY_OIDC_AUDIENCE, or enable trusted proxy identity headers with RELAY_TRUSTED_PROXY_CIDRS and an optional RELAY_TRUSTED_PROXY_SECRET. Proxy-forwarded email is treated as verified for domain-claim enrollment, gateways must strip client-supplied identity headers, and direct client access to Relay must be blocked."
tags: [log, update]
kind: Update
status: stable
---

Documented gateway authentication modes in [Production hardening](../../usage/hardening.md) and the OIDC test stack README. Deployments can pass through the original bearer or ID token with a matching `RELAY_OIDC_AUDIENCE`, or enable trusted proxy identity headers with `RELAY_TRUSTED_PROXY_CIDRS` and an optional `RELAY_TRUSTED_PROXY_SECRET`. Proxy-forwarded email is treated as verified for domain-claim enrollment, gateways must strip client-supplied identity headers, and direct client access to Relay must be blocked.
