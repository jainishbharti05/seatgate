# 0005. Idempotency keys and a webhook inbox in Postgres

Status: accepted, 2026-12-27

**Compared with the first brief:** agree, with failures not stored.

## Context

Browsers retry, users double-click, and Stripe says it [can send an event more than once and in any order](https://docs.stripe.com/webhooks).

## Decision

`Idempotency-Key` is required on creating a hold and starting checkout. The key is inserted in the same transaction as the work, so there is never a key without a result. Using a key again with a different request returns 422. Keys are deleted after 24 hours.

Webhooks are verified, stored by event id, answered with 200 and processed by the worker.

## Alternatives

- **Keys in Redis.** They could disappear while the hold remains.
- **Process webhooks inside the request.** Simpler, but Stripe asks for a [quick 2xx](https://docs.stripe.com/webhooks), and a crash would depend on Stripe's retry. In a sandbox that is only three retries over a few hours.

## Consequences

- Errors are not stored, so repeating a refused request evaluates it again. A seat that was busy a moment ago may be free now.
- Stripe stores its own 500 responses against a key. After a 5xx from Stripe, the worker reads the current state first and then uses a new key.
