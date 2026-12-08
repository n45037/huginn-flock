# ADR-0003: SSRF policy and the safe well-known client

Status: accepted
Date: 2026-12-08

## Context

A flock fetches `{url}/.well-known/huginn` from URLs supplied by untrusted
registrants, and later repeats the fetch during health checks. A naive HTTP
client would let an attacker point the flock at loopback services, private
networks, cloud metadata endpoints, or a redirect chain that reaches them.

## Decision

- All nest-controlled fetches go through `internal/verify`. Raw `http.Get` and
  ad-hoc clients are forbidden.
- HTTPS is required. Plain HTTP is accepted only for loopback hosts and only
  when the operator explicitly enables `allow_loopback_http`; production
  validation rejects that flag.
- DNS is resolved before connecting. Loopback, private, link-local, multicast,
  unspecified, documentation, benchmark, shared, transition, and reserved
  ranges are rejected, including IPv4-mapped IPv6. Explicit deny prefixes cover
  ranges that Go still classifies as global unicast.
- The client dials a validated IP address, not the hostname, and re-resolves on
  every redirect. The transport has no proxy and no cookie jar.
- At most two redirects are followed. Every target is re-checked for scheme and
  address policy.
- The total fetch deadline is 5 seconds. The response body is capped at 64 KiB
  and must use a JSON content type.
- Only the well-known JSON document is read. Icons, embeds, attachments, and
  other resources are never downloaded.
- Client headers, cookies, and authorization values are never forwarded.
- Identity comparison happens after schema validation: `nest.id`,
  `nest.public_url`, and `public_key` must match the signed action.

## Consequences

- A malicious registration cannot use the flock as an internal network proxy.
- A DNS-rebinding attempt fails because the dial target is an address that was
  already checked, and redirects are checked again.
- Development against a local nest requires `allow_loopback_http = true`; the
  setting must never be enabled in production.
- Verification failures are reported as `422 verification_failed` with a
  protocol reason and never expose raw internal errors or fetched bodies.
