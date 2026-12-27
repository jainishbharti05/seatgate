# Failure modes

No row in this table leads to a seat being sold twice, because every sale goes through the same Postgres constraints.

| What fails | What the user sees | What the system does | How we detect it |
| --- | --- | --- | --- |
| One api instance dies | One failed request, then normal. The seat map reconnects. | The load balancer uses the other instance. A half-finished transaction rolls back. The browser retries with the same idempotency key. | Health check, instance count |
| All api instances die | The page loads and says "Reconnecting" | Holds stay in Postgres and expire on time through the worker. Queue order stays in Redis. | Health check, no traffic |
| Worker dies | People stop being admitted. A paid booking stays on "Confirming". | Holds that ran out can still be resold, because creating a hold expires stale ones. Payments and webhooks wait in Postgres. Leases run out after 30 seconds. | Queue not shrinking, expiry lag, oldest unfinished payment |
| Postgres is down | "Sales are paused, your place is saved" | Booking returns 503 with `Retry-After`. Polling still works because each api instance remembers the event. The worker stops admitting people when it can't reach Postgres. | `/readyz`, error rate |
| Postgres is slow | Slower bookings, then some 429 | Pool and timeouts limit the damage. The request limit fills and extra requests get 429 quickly. | Pool wait time, p95 |
| Redis is down | People in the queue see "Reconnecting, your place is saved". Shoppers notice nothing. | No new admissions. Tokens are still checked. Rate limits fall back to per-instance memory. | Redis errors, `/readyz` detail |
| Redis comes back empty | A short pause, then the same place in line | Queue tickets restore the order | Epoch changed, logged as a warning |
| Stripe is down or slow at checkout | "Payment is taking longer than usual", with a retry | The hold is already `paying` and its timer extended. The worker repeats the create call with the same idempotency key. | Stripe error rate and latency |
| Webhooks don't arrive | Confirmation takes up to about 30 seconds longer | The worker asks Stripe for the state of unfinished payments | Bookings confirmed by polling instead of webhook |
| Webhook delivered twice or out of order | Nothing | The event id is stored once. The hold's state decides what happens, not the order of events. | Duplicate counter |
| Card is declined | Stripe's error on the form. They can try another card until the timer ends. | The PaymentIntent goes back to `requires_payment_method` and is reused | Decline counter, not an alert |
| Payment is authorized after the hold expired | "Your hold ran out. You have not been charged." | The authorization is cancelled | Counter of late authorizations |
| Process dies after booking, before capture | "Confirming" for up to 30 seconds | The row is `capture_pending`, and another worker captures it | Oldest unfinished payment |
| Capture request times out | Same as above | The worker asks Stripe for the current state before trying again | Capture retry counter |
| Capture is refused for good | "Payment failed, your seats were released" | Booking becomes `capture_failed` and the seats go back on sale | Alert on any occurrence |
| Money captured but no booking | A refund | Should be impossible. The hourly audit finds it, refunds it and raises an alert. | `seatgate_audit_violations` |
| Sweeper is late | Nothing | See worker dies | Expiry lag |
| An instance's clock is wrong | Possibly an early or late token expiry | Hold timers use only the Postgres clock and the queue uses only the Redis clock. Tokens allow 5 seconds of difference. | Token rejection rate |
| More traffic than capacity | A queue, then 429 with a wait time | See "Staying up under load" in [ARCHITECTURE.md](ARCHITECTURE.md) | 429 rate, queue length |
