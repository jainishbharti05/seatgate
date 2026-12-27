# 0011. Load tests use a fake server that speaks Stripe's API

Status: accepted, 2026-12-27

**Compared with the first brief:** new decision.

## Context

The Stripe sandbox allows [25 requests per second, and Stripe advises against load testing it](https://docs.stripe.com/rate-limits).

## Decision

`fakepay` is a small HTTP server that implements create, retrieve, confirm, capture, cancel and refund for PaymentIntents and sends signed webhooks. The app uses the same stripe-go client for both, with a different base URL through `NewBackendsWithConfig`.

## Alternatives

- **A fake behind a Go interface**. Then the real Stripe code would never run in load tests or crash tests. This way it does.
- **`stripe-mock`.** Checks request shapes but keeps no state, so a payment can't move from authorized to captured.

## Consequences

- About 500 lines to write and maintain.
- It can behave differently from Stripe, so `make test-stripe` runs the same calls against both by hand.
- `make up` uses it too, so anyone can try a purchase without a Stripe account. `make up-stripe` switches to the sandbox. Each has its own database volume, because the payments of one don't exist in the other.
