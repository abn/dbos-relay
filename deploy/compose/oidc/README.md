# Lightweight OIDC Test Stack

This directory provides a lightweight OpenID Connect (OIDC) identity provider
using Dex for local integration testing and continuous integration.

## Architecture

Dex runs as an in-memory identity provider on port 5556, preconfigured with
standard test users, an RSA signing key, and static OAuth 2.0 client
registrations. It enables validating Relay's JWT bearer authentication,
JWKS signature verification, and RFC 8628 Device Authorization Grant flows
without dependencies on external identity platforms.

## Endpoints

* OpenID Discovery: `http://localhost:5556/dex/.well-known/openid-configuration`
* JSON Web Key Set: `http://localhost:5556/dex/keys`
* Token Endpoint: `http://localhost:5556/dex/token`
* Authorization Endpoint: `http://localhost:5556/dex/auth`
* Health Check: `http://localhost:5556/dex/healthz`

## Test Accounts

The following test users are available with password `password`:

| Username | Email | User ID | Description |
|---|---|---|---|
| `admin` | `admin@example.com` | `08a5ba03-8ea8-4647-a33e-14975299fa52` | Global administrator |
| `alice` | `alice@example.com` | `18a5ba03-8ea8-4647-a33e-14975299fa53` | Standard user account |
| `bob` | `bob@acme.corp` | `28a5ba03-8ea8-4647-a33e-14975299fa54` | Domain-claim test account |

## Starting the Stack

Start the container in the background:

```bash
docker compose -f deploy/compose/oidc/docker-compose.yaml up -d
```

Or with Podman:

```bash
podman compose -f deploy/compose/oidc/docker-compose.yaml up -d
```

Verify service availability:

```bash
curl -s http://localhost:5556/dex/.well-known/openid-configuration | jq .
```

To stop the service:

```bash
docker compose -f deploy/compose/oidc/docker-compose.yaml down
```

## Configuring Relay

To connect Relay to this test provider, set the following environment variables:

```bash
export RELAY_AUTH_ENABLED=true
export RELAY_INTERNAL_SECRET="replace-with-a-strong-random-secret"
export RELAY_OIDC_ISSUER="http://localhost:5556/dex"
export RELAY_OIDC_AUDIENCE="relay-client"
```

For browser login in the dashboard, enable the OIDC authorization-code flow with PKCE and register `http://localhost:8090/auth/callback` (or `http://127.0.0.1:8090/auth/callback`) with the provider. The test stack config already includes both redirect URIs:

```bash
export RELAY_OIDC_CLIENT_ID="relay-client"
export RELAY_OIDC_CLIENT_SECRET="relay-client-secret"
export RELAY_PUBLIC_URL="http://localhost:8090"
```

`RELAY_OIDC_CLIENT_SECRET` is optional for public clients. Browser login validates the returned ID token against `RELAY_OIDC_CLIENT_ID` with nonce and PKCE checks, so the client ID can differ from `RELAY_OIDC_AUDIENCE` used for bearer tokens. Sessions use a signed `relay_session` cookie, and `POST /auth/logout` clears it when sent with an `Origin` header matching `RELAY_PUBLIC_URL`. State-changing browser requests authenticated by the session cookie must send the same matching `Origin` header. This local stack uses an HTTP issuer, so HTTP discovery endpoints are accepted; an HTTPS issuer requires HTTPS authorization and token endpoints.

## Gateway integration

When a forward-auth gateway fronts Relay, use either bearer pass-through, where the gateway forwards the original bearer or ID token and `RELAY_OIDC_AUDIENCE` matches the token's audience or client ID, or trusted proxy identity headers configured with `RELAY_TRUSTED_PROXY_CIDRS` and optional `RELAY_TRUSTED_PROXY_SECRET`. See [Production hardening](../../../docs/usage/hardening.md#authenticating-through-a-gateway) for the exact header, source restriction, and gateway stripping requirements.
