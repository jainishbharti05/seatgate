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

- About 400 lines to write and maintain. Listing PaymentIntents is added with the hourly audit that needs it.
- It can behave differently from Stripe, so a small set of tests also runs against the real sandbox by hand.
