-- Sample data for local development: `make seed`. Everything in it is invented.
-- Running it twice on one day changes nothing. On a later day it adds the
-- showtimes for the days that have come into reach since then.

-- A demo event with 500 seats. Its id is fixed so that its URL stays the same.
WITH title AS (
    INSERT INTO titles (name, category, description, languages, duration_minutes)
    VALUES ('SeatGate Demo Night', 'concert', 'Five hundred seats and nobody on stage. Made for trying out the seat map.', '{English}', 120)
    ON CONFLICT (category, lower(name)) DO UPDATE SET name = titles.name
    RETURNING id
), venue AS (
    INSERT INTO venues (name, city, address)
    VALUES ('Main Hall', 'Mumbai', '1 Harbour Road')
    ON CONFLICT (lower(city), lower(name)) DO UPDATE SET name = venues.name
    RETURNING id
), event AS (
    INSERT INTO events (id, title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
    SELECT '00000000-0000-4000-8000-000000000001', title.id, venue.id,
           now() + interval '90 days', now() - interval '10 minutes', now(), 1500
    FROM title, venue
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

INSERT INTO titles (name, category, languages, duration_minutes, min_age, description) VALUES
    ('A Slow Train North', 'movie', '{Hindi,English}', 126, 7, 'A retired engine driver takes one more trip, as a passenger, and can’t stop giving advice.'),
    ('The Last Lift Operator', 'movie', '{English}', 104, 0, 'A hotel replaces its lift, and the man who ran it for forty years refuses to get out.'),
    ('The Paper Lantern Orchestra', 'concert', '{Instrumental}', 120, 0, 'Twenty-two players, no conductor and a hundred paper lanterns that brighten with the music.'),
    ('Rain Songs', 'concert', '{Hindi,Marathi}', 120, 0, 'Songs about the monsoon, played outdoors. Bring a coat, because it goes ahead in any weather.'),
    ('Brass After Dark', 'concert', '{Instrumental}', 120, 18, 'Eleven horns and one very patient drummer.'),
    ('Two Left Feet', 'comedy', '{English,Hindi}', 75, 16, 'A dance teacher who can’t dance explains, step by step, how the career happened.'),
    ('Open Mic Finals', 'comedy', '{English}', 90, 16, 'Eight finalists get five minutes each. You choose the winner.'),
    ('The Lighthouse at Low Tide', 'theatre', '{English}', 150, 12, 'Two sisters keep a light burning for ships that stopped coming years ago.'),
    ('The Understudy', 'theatre', '{English,Kannada}', 120, 12, 'She has known every line for nine years. Tonight the lead is stuck in traffic.'),
    ('City Hoops: East v West', 'sport', '{English}', 135, 0, 'The last game before the finals. The winner plays at home.'),
    ('The Glass Garden', 'theatre', '{English}', 110, 0, 'A greenhouse, a hundred years, and everyone who ever hid in it.'),
    ('Night Swim', 'concert', '{English,Hindi}', 105, 0, 'A quiet band beside a lit pool. You may bring a towel.')
ON CONFLICT DO NOTHING;

INSERT INTO venues (name, city, address) VALUES
    ('Regent Cinema',     'Mumbai',    '14 Station Road'),
    ('Seaside Screens',   'Mumbai',    '3 Promenade'),
    ('Harbour Hall',      'Mumbai',    '22 Dock Street'),
    ('Garden Stage',      'Mumbai',    'Hill Park, east gate'),
    ('The Cellar Room',   'Mumbai',    '9 Mill Lane'),
    ('Old Mill Theatre',  'Mumbai',    '11 Mill Lane'),
    ('Dockside Arena',    'Mumbai',    '40 Dock Street'),
    ('Lakeside Pavilion', 'Bengaluru', '5 Lake View Road'),
    ('Park Playhouse',    'Bengaluru', '18 Park Road'),
    ('Brick Lane Room',   'Bengaluru', '27 Brick Lane'),
    ('Metro Screens',     'Bengaluru', '60 Metro Road'),
    ('Capital Hall',      'Delhi',     '2 Ring Road'),
    ('Lantern Cinema',    'Delhi',     '31 Old Market')
ON CONFLICT DO NOTHING;

-- The showtimes of the next 7 days. Each row plays on its days of the week, from
-- 1 for Monday to 7 for Sunday, at local time. The best seats cost price_cents,
-- and those further back 60 percent of it.
WITH plan (title, venue, city, price_cents, seat_rows, seats_per_row, days, times) AS (
    VALUES
    ('A Slow Train North',          'Regent Cinema',     'Mumbai',     900,  8, 12, '{1,3,5,6,7}'::int[], '{13:10,17:30,21:00}'::time[]),
    ('A Slow Train North',          'Seaside Screens',   'Mumbai',    1100,  6, 10, '{2,4,6,7}', '{16:45,20:20}'),
    ('A Slow Train North',          'Metro Screens',     'Bengaluru',  800,  8, 12, '{5,6,7}',   '{18:15,21:30}'),
    ('A Slow Train North',          'Lantern Cinema',    'Delhi',      800,  6, 10, '{6,7}',     '{19:00}'),
    ('The Last Lift Operator',      'Regent Cinema',     'Mumbai',     900,  8, 12, '{2,4,6}',   '{15:00,19:45}'),
    ('The Last Lift Operator',      'Lantern Cinema',    'Delhi',      800,  6, 10, '{3,5,7}',   '{17:00}'),
    ('The Paper Lantern Orchestra', 'Harbour Hall',      'Mumbai',    4500, 10, 16, '{5,6}',     '{19:30}'),
    ('The Paper Lantern Orchestra', 'Garden Stage',      'Mumbai',    4000, 10, 14, '{7}',       '{18:00}'),
    ('The Paper Lantern Orchestra', 'Capital Hall',      'Delhi',     4200, 10, 16, '{3}',       '{19:30}'),
    ('Rain Songs',                  'Garden Stage',      'Mumbai',    3800, 10, 14, '{4,6}',     '{20:00}'),
    ('Brass After Dark',            'Lakeside Pavilion', 'Bengaluru', 4000, 10, 14, '{5,6}',     '{20:00}'),
    ('Two Left Feet',               'The Cellar Room',   'Mumbai',    1800,  6, 10, '{4,5,6}',   '{20:30}'),
    ('Two Left Feet',               'Brick Lane Room',   'Bengaluru', 1600,  6, 10, '{2}',       '{20:45}'),
    ('Open Mic Finals',             'Brick Lane Room',   'Bengaluru', 1200,  6, 10, '{1,7}',     '{20:45}'),
    ('The Lighthouse at Low Tide',  'Old Mill Theatre',  'Mumbai',    3200,  8, 14, '{3,4,5,7}', '{19:00}'),
    ('The Understudy',              'Park Playhouse',    'Bengaluru', 2800,  8, 14, '{4,5,6}',   '{19:00}'),
    ('The Understudy',              'Capital Hall',      'Delhi',     3000, 10, 16, '{1}',       '{19:00}'),
    ('City Hoops: East v West',     'Dockside Arena',    'Mumbai',    2500, 12, 20, '{6,7}',     '{18:00}')
), showtimes AS (
    SELECT t.id AS title_id, v.id AS venue_id, (day + clock) AT TIME ZONE 'Asia/Kolkata' AS starts_at,
           now() - interval '10 minutes' AS lobby_opens_at, now() AS sale_starts_at,
           p.price_cents, p.seat_rows, p.seats_per_row
    FROM plan p
    JOIN titles t ON t.name = p.title
    JOIN venues v ON v.name = p.venue AND v.city = p.city
    CROSS JOIN LATERAL unnest(p.times) AS clock
    -- From tomorrow on, so that nothing starts in the past.
    CROSS JOIN generate_series(1, 7) AS ahead
    CROSS JOIN LATERAL (SELECT (now() AT TIME ZONE 'Asia/Kolkata')::date + ahead AS day) d
    WHERE extract(isodow FROM day) = ANY (p.days)
      AND NOT EXISTS (
          SELECT 1 FROM events e
          WHERE e.title_id = t.id AND e.venue_id = v.id AND e.starts_at = (day + clock) AT TIME ZONE 'Asia/Kolkata')
    UNION ALL
    -- Coming soon: not on sale yet, and one date is enough.
    SELECT t.id, v.id, (today + s.plays_in + s.clock) AT TIME ZONE 'Asia/Kolkata',
           (today + s.sale_in + time '09:55') AT TIME ZONE 'Asia/Kolkata',
           (today + s.sale_in + time '10:00') AT TIME ZONE 'Asia/Kolkata',
           s.price_cents, 10, 14
    FROM (VALUES
        ('The Glass Garden', 'Old Mill Theatre', 'Mumbai',    3400, 10, 38, time '19:00'),
        ('Night Swim',       'Lakeside Pavilion', 'Bengaluru', 3600, 14, 45, time '20:30')
    ) AS s (title, venue, city, price_cents, sale_in, plays_in, clock)
    JOIN titles t ON t.name = s.title
    JOIN venues v ON v.name = s.venue AND v.city = s.city
    CROSS JOIN (SELECT (now() AT TIME ZONE 'Asia/Kolkata')::date AS today) d
    WHERE NOT EXISTS (SELECT 1 FROM events e WHERE e.title_id = t.id AND e.starts_at > now())
), new_events AS (
    INSERT INTO events (title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
    SELECT title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, 1500 FROM showtimes
    RETURNING id, title_id, venue_id, starts_at
), new_sections AS (
    INSERT INTO sections (event_id, name, price_cents, position)
    SELECT e.id, part.name, s.price_cents * part.percent / 100, part.position
    FROM new_events e
    JOIN showtimes s USING (title_id, venue_id, starts_at)
    CROSS JOIN (VALUES ('Stalls', 100, 1), ('Balcony', 60, 2)) AS part (name, percent, position)
    RETURNING id, event_id, position
)
INSERT INTO seats (event_id, section_id, row_label, seat_number)
SELECT e.id, sec.id, chr(64 + r.n), seat.n
FROM new_sections sec
JOIN new_events e ON e.id = sec.event_id
JOIN showtimes s USING (title_id, venue_id, starts_at)
-- The last third of the rows are the balcony.
CROSS JOIN LATERAL generate_series(1, CASE sec.position WHEN 1 THEN s.seat_rows - s.seat_rows / 3 ELSE s.seat_rows / 3 END) AS r (n)
CROSS JOIN LATERAL generate_series(1, s.seats_per_row) AS seat (n)
ORDER BY e.starts_at, sec.id, r.n, seat.n;
