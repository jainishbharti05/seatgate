-- Read by every api instance each time Prometheus asks, so these stay cheap.

-- name: OpenSales :many
-- The same events as OpenQueues. The rate is 0 until the sale starts. Seats
-- count as available by the same rules as in SeatMap.
SELECT e.id,
       (CASE WHEN e.sale_starts_at <= now() THEN e.admit_per_minute ELSE 0 END)::integer AS admission_rate,
       (SELECT count(*) FROM seats s
        LEFT JOIN seat_claims c ON c.seat_id = s.id AND c.live
        LEFT JOIN holds h ON h.id = c.hold_id
        WHERE s.event_id = e.id AND (h.id IS NULL OR h.status <> 'booked' AND h.expires_at <= now())) AS seats_available
FROM events e
WHERE e.lobby_opens_at <= now() AND e.starts_at > now()
ORDER BY e.id;

-- name: Backlog :one
-- How many seconds the worker is behind. next_attempt_at can't tell for work
-- that fails again and again, because every attempt moves it. So this counts
-- from when the work came up: when the payment was started, or when the hold
-- was booked or ended. While the shopper is still paying, nothing is overdue
-- except asking Stripe about it.
SELECT coalesce((
           SELECT extract(epoch FROM now() - min(h.expires_at))
           FROM holds h
           WHERE h.status IN ('active', 'paying') AND h.expires_at <= now()
       ), 0)::float8 AS hold_expiry_lag,
       greatest(0, (
           SELECT max(extract(epoch FROM now() - CASE p.status
                      WHEN 'creating' THEN p.created_at
                      WHEN 'requires_payment' THEN p.next_attempt_at
                      ELSE h.closed_at END))
           FROM payments p JOIN holds h ON h.id = p.hold_id
           WHERE p.status IN ('creating', 'requires_payment', 'capture_pending', 'cancel_pending', 'refund_pending')
       ))::float8 AS oldest_unfinished_payment;
