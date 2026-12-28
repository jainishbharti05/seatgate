# Failure modes

No row in this table leads to a seat being sold twice, because every sale goes through the same Postgres constraints. `make demo-failure` causes four of them during a sale: a dead api instance, missing webhooks, a dead worker and a Redis restart. [The results](LOAD_TESTS.md#day-13-parts-fail-during-a-sale) show how long each took to recover.

| What fails | What the user sees | What the system does | How we detect it |
| --- | --- | --- | --- |
| One api instance dies | One failed request, then normal. The seat map reconnects. | The load balancer uses the other instance. A half-finished transaction rolls back. The browser retries with the same idempotency key. | Health check, the targets page of Prometheus |
| All api instances die | The page loads and says "Reconnecting" | Holds stay in Postgres and expire on time through the worker. Queue order stays in Redis. | Alert `ApiDown` |
| Worker dies | People stop being admitted. A paid booking stays on "Confirming". | Holds that ran out can still be resold, because creating a hold expires stale ones. Payments and webhooks wait in Postgres. Leases run out after 30 seconds. | Alerts `QueueStuck`, `HoldsNotSwept`, `PaymentsStuck` |
| Postgres is down | "Sales are paused, your place is saved" | Booking returns 503 with `Retry-After`. Polling still works because each api instance remembers the event. The worker stops admitting people when it can't reach Postgres. | Alerts `DatabaseDown`, `BookingErrors`, and `/readyz` |
| Postgres is slow | Slower bookings, then some 429 | Pool and timeouts limit the damage. The request limit fills and extra requests get 429 quickly. | Dashboard: wait for a connection, p95 of holds |
| Redis is down | People in the queue see "Reconnecting, your place is saved". Shoppers notice nothing. | No new admissions. Tokens are still checked. Rate limits fall back to per-instance memory. | Alert `DatabaseDown`, and `/readyz` |
| Redis comes back empty | A short pause, then the same place in line | Queue tickets restore the order | Epoch changed, logged as a warning |
| Stripe is down or slow at checkout | "Payment is taking longer than usual", with a retry | The hold is already `paying` and its timer extended. The worker repeats the create call with the same idempotency key. | `http_client_request_duration_seconds`, and `BookingErrors` for failed checkouts |
| Webhooks don't arrive | Confirmation takes up to about 30 seconds longer | The worker asks Stripe for the state of unfinished payments | Dashboard: bookings confirmed by polling instead of webhook |
| Webhook delivered twice or out of order | Nothing | The event id is stored once. The hold's state decides what happens, not the order of events. | `seatgate_webhooks_total` with `result="duplicate"` |
| Card is declined | Stripe's error on the form. They can try another card until the timer ends. | The PaymentIntent goes back to `requires_payment_method` and is reused | Not counted. Stripe shows it, and it is not our failure. |
| Payment is authorized after the hold expired | "Your hold ran out. You have not been charged." | The authorization is cancelled | The payment is `canceled` in Postgres. Not counted. |
| Process dies after booking, before capture | "Confirming" for up to 30 seconds | The row is `capture_pending`, and another worker captures it | Alert `PaymentsStuck` |
| Capture request times out | Same as above | The worker asks Stripe for the current state before trying again | `seatgate_payment_step_failures_total` |
| Capture is refused for good | "Payment failed, your seats were released" | Booking becomes `capture_failed` and the seats go back on sale | Alert `CaptureRefused` |
| Stripe fails while a canceled booking is refunded | "Refund on its way" for longer | The seats are already on sale again. The worker repeats the refund until Stripe has done it, and it is paid once. | Alert `PaymentsStuck` |
| Money captured but no booking | A refund | Should be impossible. The hourly audit finds it, refunds it and raises an alert. | Alert `AuditViolation` |
| A paid hold has a seat that is already sold | The seat map again, without a reason. They are not charged. | Should be impossible. The unique index on `booking_seats` refuses the booking, and the authorization is canceled instead of trying forever. | An error in the log: "already sold" |
| Mail server is down | The code for signing in comes late, or never. Tickets come late too, but they are also under "Your orders". | Emails wait in Postgres. The worker tries again after 2 seconds, then 4, up to 5 minutes, and gives up when the code has ended, or after 3 days for tickets. | `seatgate_emails_total` with `result="failed"` or `"expired"`, and the log |
| Worker dies while it sends an email | The code or the tickets come up to 30 seconds late, in rare cases twice | The email is deleted only after the mail server has it, so another worker sends it | Same as above |
| The answer to a scan at the gate is lost | The page asks again and says not to let the person in yet | The same scan has the same id, so it gets the same answer instead of "already used" | Nothing, it repairs itself |
| Sweeper is late | Nothing | See worker dies | Alert `HoldsNotSwept` |
| An instance's clock is wrong | Possibly an early or late token expiry | Hold timers use only the Postgres clock and the queue uses only the Redis clock. Tokens allow 5 seconds of difference. | `seatgate_booking_requests_total` with `code="admission_expired"` |
| More traffic than capacity | A queue, then 429 with a wait time | See "Staying up under load" in [ARCHITECTURE.md](ARCHITECTURE.md) | Alert `QueueLong`, and `code="over_capacity"` in the booking requests |
