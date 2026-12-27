# 0004. Authorize the card, book the seat, then capture

Status: accepted, 2026-12-27

**Compared with the first brief:** changes the decision to charge and then refund.

## Context

A payment can succeed after the hold is gone. If the card is charged first, we have taken money for nothing and must refund it. Refunds are slow for the customer.

## Decision

Create the PaymentIntent with [`capture_method=manual`](https://docs.stripe.com/payments/place-a-hold-on-a-payment-method). When the card is authorized, confirm the booking in Postgres, then capture. If the hold is gone, cancel the authorization. The hold is extended once, when checkout starts.

The reconciliation job stays. The payment worker finishes anything stuck. An hourly audit also lists recent PaymentIntents at Stripe and refunds any that were captured without a confirmed booking. By design it should find none.

## Alternatives

- **Charge, then refund.** Works with more payment methods, but charges people for seats they don't get.
- **Stripe Checkout page.** Less front-end work, but it adds a redirect and a separate session expiry to keep in step with the hold.

## Consequences

- Cards only, because [some methods don't support this](https://docs.stripe.com/payments/place-a-hold-on-a-payment-method).
- One more step, so one more place to crash. `capture_pending` rows are picked up by any worker.
- An authorization lasts about 7 days, far more than we need.
- A bank may show a cancelled authorization for a few days. The message to the user says they were not charged.
