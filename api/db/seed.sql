-- A demo event with 500 seats for local development: `make seed`.
-- The event id is fixed so that URLs stay the same, and running this twice
-- changes nothing.
WITH event AS (
    INSERT INTO events (id, name, venue, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
    VALUES ('00000000-0000-4000-8000-000000000001', 'SeatGate Demo Night', 'Main Hall',
            now() + interval '90 days', now() - interval '10 minutes', now(), 1500)
    ON CONFLICT (id) DO NOTHING
    RETURNING id
), layout (name, price_cents, position, row_count, seats_per_row) AS (
    VALUES ('Floor',   12000, 1, 10, 20),
           ('Lower',    8000, 2, 10, 20),
           ('Balcony',  4500, 3,  5, 20)
), new_sections AS (
    INSERT INTO sections (event_id, name, price_cents, position)
    SELECT event.id, l.name, l.price_cents, l.position
    FROM event CROSS JOIN layout l
    RETURNING id, event_id, name
)
INSERT INTO seats (event_id, section_id, row_label, seat_number)
SELECT s.event_id, s.id, chr(64 + r.n), seat.n
FROM new_sections s
JOIN layout l ON l.name = s.name
CROSS JOIN LATERAL generate_series(1, l.row_count) AS r (n)
CROSS JOIN LATERAL generate_series(1, l.seats_per_row) AS seat (n)
ORDER BY l.position, r.n, seat.n;
