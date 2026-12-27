# 0007. Admission tokens are checked when creating a hold

Status: accepted, 2026-12-27

**Compared with the first brief:** agree with signed tokens. Changes where they are checked.

## Context

Booking endpoints must know that someone was admitted, without asking Redis each time.

## Decision

An HS256 JWT valid for 10 minutes, tied to one user and one event, checked on `POST /holds`. Checkout does not check it, because the user's own unexpired hold is the permission.

## Alternatives

- **Check on every call, as in the brief.** A token that expires during checkout would cost the user their seats.
- **Look up admission in Redis.** Can be cancelled, but bookings stop when Redis does.
- **EdDSA signatures.** Useful only if another service must verify tokens without being able to create them.

## Consequences

- Tokens can't be cancelled early.
- The most people shopping at once is the admission rate times 10 minutes.
