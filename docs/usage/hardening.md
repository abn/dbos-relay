---
type: HowTo
order: 9
---

# Production Hardening

Operational guidance for securing Relay in production deployments.

## TLS termination and reverse proxies

Relay can terminate TLS directly or run behind a fronting reverse proxy (such as Envoy, NGINX, Traefik, or a Kubernetes Ingress Controller).

### In-process TLS

To terminate TLS directly in Relay, configure `RELAY_TLS_CERT_FILE` and `RELAY_TLS_KEY_FILE`:

```bash
export RELAY_TLS_CERT_FILE=/path/to/server.crt
export RELAY_TLS_KEY_FILE=/path/to/server.key
./bin/relay serve
```

Both variables must be set together. When configured, Relay binds an HTTPS listener on `RELAY_LISTEN_ADDR`.

### Reverse proxy deployment and URI logging warning

When deploying Relay behind a TLS-terminating reverse proxy, take special care with request logging:

> [!WARNING]
> Reverse proxies fronting Relay must not log the request URI or request path for WebSocket connections.
> In the Conductor executor protocol, the executor credentials (conductor API key) are transmitted in the WebSocket path (`/websocket/{appName}/{conductorKey}`). Logging full request URIs will leak sensitive credentials into proxy access logs.

Configure your proxy access logs to log request paths only for standard HTTP REST paths, or strip path arguments for `/websocket/*`.

## Browser OIDC login

Relay can run an authorization-code login flow with PKCE so operators can sign in to the dashboard without pasting an API key or bearer token. Browser login is enabled by `RELAY_OIDC_CLIENT_ID` and requires `RELAY_OIDC_ISSUER`, `RELAY_OIDC_AUDIENCE`, `RELAY_PUBLIC_URL`, and `RELAY_INTERNAL_SECRET`:

```bash
export RELAY_OIDC_ISSUER="https://idp.example.org"
export RELAY_OIDC_AUDIENCE="relay-api"
export RELAY_OIDC_CLIENT_ID="relay-browser"
export RELAY_OIDC_CLIENT_SECRET="replace-with-client-secret"
export RELAY_PUBLIC_URL="https://relay.example.org"
export RELAY_INTERNAL_SECRET="replace-with-a-strong-random-secret"
```

Register `{RELAY_PUBLIC_URL}/auth/callback` as an allowed redirect URI with the identity provider. `RELAY_OIDC_CLIENT_SECRET` is optional and is only sent to the token endpoint for confidential clients. `RELAY_PUBLIC_URL` must be an http or https base URL with a host and no query or fragment; trailing slashes are removed.

The bearer audience and browser login client ID are validated independently. Bearer tokens presented to the API still require `RELAY_OIDC_AUDIENCE` in their `aud` claim. The ID token returned by the browser login flow must be issued for `RELAY_OIDC_CLIENT_ID`, with a matching nonce and signature, even when that client ID differs from `RELAY_OIDC_AUDIENCE`.

Discovery authorization and token endpoints must use HTTPS whenever `RELAY_OIDC_ISSUER` uses HTTPS, regardless of the public URL scheme. HTTP provider endpoints are accepted only for an explicit `http://` issuer such as a local development stack; otherwise `/auth/login` returns 503 and token exchange fails closed with 502. OIDC discovery endpoints also reject embedded userinfo and URL fragments.

Endpoints:

- `GET /auth/status` is public and side-effect free. It returns `{"loginEnabled": bool, "authenticated": bool, "method": "proxy" | "session" | "none"}` without a database lookup or user provisioning. `method` is `proxy` for an authenticated trusted-proxy request, `session` for a valid session cookie, and `none` otherwise. When `method` is `proxy` and `RELAY_PROXY_LOGOUT_URL` is configured, the response also includes `proxyLogoutUrl`. When trusted proxy credentials are present but `proxy` is disallowed by `RELAY_AUTH_METHODS`, the response reports `authenticated: false`, `method: "none"`, and no `proxyLogoutUrl` without falling back to a session cookie. When `session` is disallowed, a session cookie is not reported and `loginEnabled` is false. The response never exposes proxy secrets or session tokens.
- `GET /auth/login` starts the flow and accepts an optional relative `return_to` path, defaulting to `/`. Unsafe destinations are discarded in favor of `/`. The flow stores signed state, nonce, and PKCE verifier data in an HttpOnly cookie scoped to `/auth` for about ten minutes.
- `GET /auth/callback` validates the signed state and nonce, exchanges the authorization code with the PKCE verifier, validates the ID token, provisions the user with the same domain-claim and organization rules as OIDC bearer login, sets the session cookie, clears the state cookie, and redirects to the safe `return_to` path. Errors return RFC 9457 problem responses and never redirect to an untrusted URL.
- `POST /auth/logout` clears the session cookie and returns 204. When browser login is enabled it requires an `Origin` header matching the origin of `RELAY_PUBLIC_URL`; a missing or cross-origin `Origin` returns 403 without clearing the cookie. When browser login is disabled, logout clears any session cookie and returns 204 without an origin check so API-key and bearer sign-out still works cleanly.

The `relay_session` cookie is signed with HMAC-SHA256 using `RELAY_INTERNAL_SECRET`, contains only the subject and expiry, and never contains an access token. It is HttpOnly, SameSite=Lax, scoped to `/`, marked Secure when `RELAY_PUBLIC_URL` is https, and expires after 12 hours by default. `GET /auth/status`, `GET /auth/login`, `GET /auth/callback`, and `POST /auth/logout` responses set `Cache-Control: no-store` and `Referrer-Policy: no-referrer`.

Authentication precedence is an explicit `Authorization` header or query bearer token, then trusted proxy identity headers, then a valid session cookie. Cookie-authenticated requests using methods other than GET, HEAD, or OPTIONS must send an `Origin` header matching the origin of `RELAY_PUBLIC_URL`; a missing or cross-origin `Origin` returns 403. Bearer, API key, and trusted proxy requests are not subject to the cookie origin check.

## Restricting authentication methods

By default Relay accepts every HTTP API authentication method: OIDC bearer tokens, API keys, trusted proxy identity headers, and browser sessions. Set `RELAY_AUTH_METHODS` to a comma-separated allowlist of `bearer`, `api_key`, `proxy`, and `session` to restrict which methods are accepted. Surrounding whitespace around entries is ignored. An unset or empty variable allows every method. Whitespace-only values, empty entries, unknown values, `local`, `none`, and duplicates are rejected at startup. Leaving `session` out while `RELAY_OIDC_CLIENT_ID` is set is also rejected, because the browser login flow would be unusable.

A deployment behind an identity-aware gateway can accept only gateway-asserted identity:

```bash
export RELAY_TRUSTED_PROXY_CIDRS="10.0.0.0/8"
export RELAY_TRUSTED_PROXY_SECRET="replace-with-a-shared-secret"
export RELAY_INTERNAL_SECRET="replace-with-a-strong-random-secret"
export RELAY_AUTH_METHODS="proxy"
```

Relay determines the credential path first: an explicit `Authorization` header or `?token=` query parameter is an API key when the token starts with `dbos_` and a bearer token otherwise; trusted proxy headers are proxy; a valid session cookie is session. If that method is not in `RELAY_AUTH_METHODS`, Relay returns 401 with detail `Authentication method not allowed` and does not authenticate, provision, or fall back to another method. For example, with `RELAY_AUTH_METHODS="proxy"`, a request carrying an `Authorization` header and valid proxy headers is rejected instead of using the proxy headers. Malformed bearer headers and requests with no credentials keep their existing error details.

`RELAY_AUTH_METHODS` applies to HTTP API authentication; WebSocket executor authentication is unchanged. The allowlist does not enable authentication on its own, and an explicit method path still takes precedence over lower-precedence methods. Omitting `session` makes browser login unavailable: `/auth/login` and `/auth/callback` return 404, `/auth/status` reports no authenticated session and `loginEnabled: false`, and session cookies are rejected with 401 `Authentication method not allowed`; `/auth/logout` still clears the cookie. Omitting `proxy` makes `/auth/status` ignore trusted proxy headers and omit `proxyLogoutUrl` without falling back to a session cookie.

## Authenticating through a gateway

Relay supports two patterns when a forward-auth or identity-aware gateway fronts it. Choose the pattern that matches where the gateway obtains credentials.

### Bearer pass-through

The gateway forwards the caller's original OIDC access token or ID token in the `Authorization: Bearer <token>` header without replacing it. Relay validates the token directly:

```bash
export RELAY_OIDC_ISSUER="https://idp.example.org"
export RELAY_OIDC_AUDIENCE="relay-client"
export RELAY_INTERNAL_SECRET="replace-with-a-strong-random-secret"
```

Set `RELAY_OIDC_AUDIENCE` to the token's `aud` claim. When the gateway forwards an ID token, this is typically the registered client ID; when it forwards an access token, use the audience or resource indicator configured for Relay. A token minted for a different client will fail validation. The gateway must preserve the original token and must not accept a client-supplied bearer token without validating it first.

### Trusted proxy identity headers

Relay can also accept identity asserted by a trusted reverse proxy, with no OIDC issuer configured. Enable it with a comma-separated list of source IP addresses or CIDRs:

```bash
export RELAY_TRUSTED_PROXY_CIDRS="10.0.0.0/8,192.168.1.10"
export RELAY_TRUSTED_PROXY_SECRET="replace-with-a-shared-secret"
export RELAY_INTERNAL_SECRET="replace-with-a-strong-random-secret"
```

Configuration contract:

- `RELAY_TRUSTED_PROXY_CIDRS` is required to enable proxy authentication. Each entry is a single IP address or CIDR and must be valid. Relay checks the request's actual remote address (`r.RemoteAddr`) against these prefixes and never uses `X-Forwarded-For` for the trust decision.
- `RELAY_TRUSTED_PROXY_SECRET` is optional. When set, trusted proxy requests must carry `X-Relay-Proxy-Secret` matching the configured value in constant time. Setting the secret without `RELAY_TRUSTED_PROXY_CIDRS` is rejected. When `RELAY_TRUSTED_PROXY_CIDRS` is configured without the secret, Relay logs a startup warning because any source inside those prefixes can assert proxy identity headers.
- `RELAY_PROXY_LOGOUT_URL` is optional. When set, Relay trims surrounding whitespace and requires an absolute `http` or `https` URL with a host and no embedded userinfo. Query strings are allowed. Relay returns it as `proxyLogoutUrl` only in `/auth/status` responses authenticated by a trusted proxy. The console hides sign-in affordances for proxy-authenticated sessions and renders a sign-out button that clears any locally saved API key, makes a best-effort `POST /auth/logout` to clear a Relay session cookie, and then navigates to this gateway logout URL; when the variable is unset, the console hides sign-out for those sessions.
- Proxy authentication counts as authentication being enabled, so `RELAY_INTERNAL_SECRET` is required. `RELAY_OIDC_ISSUER` and `RELAY_OIDC_AUDIENCE` are not required for proxy-only deployments.
- An explicit `Authorization` header or `?token=` query parameter always takes precedence over proxy headers, whether or not OIDC is configured. In a proxy-only deployment, a stray bearer or query token is treated as an explicit bearer credential and fails with 401 `OIDC validator not configured` when bearer authentication is allowed, or 401 `Authentication method not allowed` when the credential method is excluded by `RELAY_AUTH_METHODS`; the proxy identity is not used.

Header contract:

| Header | Required | Meaning |
|---|---|---|
| `X-Auth-Request-User` | Yes | Stable subject identifier for the authenticated user. |
| `X-Auth-Request-Email` | No | User email address. Relay treats it as verified for domain-claim enrollment. |
| `X-Auth-Request-Preferred-Username` | No | Requested username; must match `[a-zA-Z0-9_.-]{1,64}`. When empty, Relay derives the username from the email local part, then the subject. |

Relay trims header values and rejects an empty subject or a value that cannot produce a valid username. Other headers such as roles or groups are ignored; organisation membership and permissions are still resolved from Relay's own database and are never granted from proxy headers.

Gateway obligations:

- Strip every client-supplied `X-Auth-Request-*` and `X-Relay-Proxy-Secret` header before adding authenticated values.
- Strip any client-supplied `Authorization` header and `token` query parameter, or do not forward them, when using trusted proxy identity headers. Otherwise Relay treats them as explicit bearer credentials ahead of the proxy headers.
- Only forward email addresses that the gateway has verified.
- Send the request from a source address inside `RELAY_TRUSTED_PROXY_CIDRS`. Requests from untrusted source addresses have their proxy headers ignored and fail authentication.

> [!WARNING]
> Do not expose Relay directly to clients when proxy authentication is enabled. Restrict the Relay listener with network policy or a firewall so only the configured proxy addresses can connect, and keep the trusted CIDR list limited to those proxies. A direct network path bypasses the gateway's header stripping, email verification, and access controls.

### Container networks and NAT

Container runtime and cluster networking can change the source address Relay sees. Rootless Podman, Docker's userland proxy, and Kubernetes SNAT can make client connections appear from a container, NAT, or proxy address rather than the gateway address an operator expects. `RELAY_TRUSTED_PROXY_CIDRS` must contain only the proxy addresses that actually reach Relay. Do not widen it to a shared pod or node network unless every address in that range is a trusted gateway, because any host in the range can send proxy headers. Set `RELAY_TRUSTED_PROXY_SECRET` as well so an adjacent source on the same network cannot spoof the trusted proxy headers.

### Verify what Relay sees

Each `http request` access log line records the address Relay used for the trust decision and the resolved authentication path:

- `remote_addr` is the request's actual source address, matching the address checked against `RELAY_TRUSTED_PROXY_CIDRS`.
- `auth_method` is `bearer`, `api_key`, `proxy`, `session`, `local`, or `none`.
- `subject` is the authenticated subject, or empty when the request has no authenticated identity.

Send a test request through the gateway and inspect the matching `http request` log entry. Confirm that `remote_addr` is the address of the proxy that should reach Relay, that `auth_method` matches the expected path (`proxy` for trusted proxy headers, `bearer` for OIDC tokens, `api_key` for API keys, or `session` for browser sessions), and that `subject` matches the identity the gateway asserted. If a request expected to authenticate through the gateway logs `auth_method` `none` or a `remote_addr` outside `RELAY_TRUSTED_PROXY_CIDRS`, Relay did not accept the proxy identity; check the gateway source address, listener routing, and forwarded headers.

## Peer forwarding across Relay instances

In multi-instance deployments, Relay instances forward requests across instances when an application executor is connected to a peer.

- By default, peer forwarding dials `http://` against the peer instance's advertise address and port.
- When instances run behind TLS or use in-process TLS certificates, configure `RELAY_PEER_SCHEME=https` or supply an `https://` prefix in `RELAY_ADVERTISE_ADDRESS`.
- Instance-to-instance forwards are authenticated using HMAC-SHA256 signatures via `RELAY_INTERNAL_SECRET`. Ensure `RELAY_INTERNAL_SECRET` is set to a strong random key in multi-node deployments.
