---
type: Log Entry
title: "Documented Relay-native OIDC browser login in Production hardening and Quickstart, and updated the dashboard acceptance checklist and OIDC test stack. RELAY_OIDC_CLIENT_ID enables authorization-code + PKCE login with RELAY_OIDC_ISSUER, RELAY_PUBLIC_URL, and optional RELAY_OIDC_CLIENT_SECRET; browser ID tokens validate against the client ID while API bearer tokens keep RELAY_OIDC_AUDIENCE. Signed HttpOnly session cookies, /auth/logout, origin-checked cookie mutations, and the dashboard SSO and sign-out affordances are documented with the /auth/callback redirect URI."
description: "Documented Relay-native OIDC browser login in Production hardening and Quickstart, and updated the dashboard acceptance checklist and OIDC test stack. RELAY_OIDC_CLIENT_ID enables authorization-code + PKCE login with RELAY_OIDC_ISSUER, RELAY_PUBLIC_URL, and optional RELAY_OIDC_CLIENT_SECRET; browser ID tokens validate against the client ID while API bearer tokens keep RELAY_OIDC_AUDIENCE. Signed HttpOnly session cookies, /auth/logout, origin-checked cookie mutations, and the dashboard SSO and sign-out affordances are documented with the /auth/callback redirect URI."
tags: [log, update]
kind: Update
status: stable
---

Documented Relay-native OIDC browser login in [Production hardening](../../usage/hardening.md) and [Quickstart](../../usage/quickstart.md), and updated the dashboard acceptance checklist and OIDC test stack. `RELAY_OIDC_CLIENT_ID` enables authorization-code + PKCE login with `RELAY_OIDC_ISSUER`, `RELAY_PUBLIC_URL`, and optional `RELAY_OIDC_CLIENT_SECRET`; browser ID tokens validate against the client ID while API bearer tokens keep `RELAY_OIDC_AUDIENCE`. Signed HttpOnly session cookies, `/auth/logout`, origin-checked cookie mutations, and the dashboard SSO and sign-out affordances are documented with the `/auth/callback` redirect URI.
