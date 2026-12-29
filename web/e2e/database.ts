import { execFileSync } from "node:child_process";

function compose(service: string, ...command: string[]): string {
  return execFileSync("docker", ["compose", "-f", "../deploy/compose.yaml", "exec", "-T", service, ...command], { encoding: "utf8" }).trim();
}

const sql = (statement: string) =>
  compose("postgres", "psql", "-U", "seatgate", "-d", "seatgate", "-v", "ON_ERROR_STOP=1", "-qtA", "-c", statement);

const events: string[] = [];

/** Creates an event with one row of seats and returns its id. */
export function newEvent(holdSeconds: number, paymentSeconds = 600, admitPerMinute = 6000, seats = 10): string {
  const eventId = sql(`
    WITH title AS (
      INSERT INTO titles (name, category) VALUES ('Browser test ' || gen_random_uuid(), 'concert') RETURNING id
    ), venue AS (
      INSERT INTO venues (name, city) VALUES ('Hall ' || gen_random_uuid(), 'Mumbai') RETURNING id
    ), event AS (
      INSERT INTO events (title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute, hold_seconds, payment_seconds)
      SELECT title.id, venue.id, now() + interval '2 days', now(), now(), ${admitPerMinute}, ${holdSeconds}, ${paymentSeconds}
      FROM title, venue RETURNING id
    ), section AS (
      INSERT INTO sections (event_id, name, price_cents, position)
      SELECT id, 'Floor', 5000, 1 FROM event RETURNING id, event_id
    ), new_seats AS (
      INSERT INTO seats (event_id, section_id, row_label, seat_number)
      SELECT event_id, id, 'A', n FROM section, generate_series(1, ${seats}) n
    )
    SELECT id FROM event`);
  events.push(eventId);
  return eventId;
}

/** Adds a showtime of the same title, hours after the first one, at its venue or another one. */
export function addShowtime(eventId: string, hours: number, otherVenue?: string) {
  const venue = otherVenue
    ? `INSERT INTO venues (name, city) VALUES ('${otherVenue}', 'Delhi') RETURNING id`
    : `SELECT venue_id AS id FROM events WHERE id = '${eventId}'`;
  events.push(sql(`
    WITH venue AS (${venue}), event AS (
      INSERT INTO events (title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
      SELECT e.title_id, venue.id, e.starts_at + interval '${hours} hours', now(), now(), 100
      FROM events e, venue WHERE e.id = '${eventId}' RETURNING id
    ), section AS (
      INSERT INTO sections (event_id, name, price_cents, position)
      SELECT id, 'Floor', 5000, 1 FROM event RETURNING id, event_id
    ), new_seats AS (
      INSERT INTO seats (event_id, section_id, row_label, seat_number) SELECT event_id, id, 'A', 1 FROM section
    )
    SELECT id FROM event`));
}

export function setRate(eventId: string, admitPerMinute: number) {
  sql(`UPDATE events SET admit_per_minute = ${admitPerMinute} WHERE id = '${eventId}'`);
}

export function openSaleIn(eventId: string, seconds: number) {
  sql(`UPDATE events SET sale_starts_at = now() + interval '${seconds} seconds' WHERE id = '${eventId}'`);
}

/** Moves the start, for example to one that is too close to cancel. */
export function startIn(eventId: string, hours: number) {
  sql(`UPDATE events SET starts_at = now() + interval '${hours} hours' WHERE id = '${eventId}'`);
}

/** Moves the sale and the show into the past. */
export function endYesterday(eventId: string) {
  sql(`
    UPDATE events SET starts_at = now() - interval '1 day', sale_starts_at = now() - interval '2 days', lobby_opens_at = now() - interval '2 days'
    WHERE id = '${eventId}'`);
}

/** Moves the start to noon at the venue, in two days. */
export function startAtNoon(eventId: string) {
  sql(`
    UPDATE events e SET starts_at = (date_trunc('day', now() AT TIME ZONE v.time_zone) + interval '2 days 12 hours') AT TIME ZONE v.time_zone
    FROM venues v WHERE v.id = e.venue_id AND e.id = '${eventId}'`);
}

/** Someone gets in with the first ticket of this event. */
export function useFirstTicket(eventId: string) {
  sql(`
    UPDATE tickets SET used_at = now(), scan_id = gen_random_uuid() WHERE id = (
      SELECT min(t.id) FROM tickets t JOIN seats s ON s.id = t.seat_id WHERE s.event_id = '${eventId}')`);
}

/** Adds a second section with one row of three seats, for $30 each. */
export function addBalcony(eventId: string) {
  sql(`
    WITH section AS (
      INSERT INTO sections (event_id, name, price_cents, position) VALUES ('${eventId}', 'Balcony', 3000, 2) RETURNING id, event_id
    )
    INSERT INTO seats (event_id, section_id, row_label, seat_number)
    SELECT event_id, id, 'A', n FROM section, generate_series(1, 3) n`);
}

/** Holds a seat for someone else, without going through the page. */
export function takeSeat(eventId: string, seat: number) {
  sql(`
    WITH person AS (
      INSERT INTO users (email) VALUES (gen_random_uuid() || '@example.com') RETURNING id
    ), hold AS (
      INSERT INTO holds (event_id, user_id, status, total_cents, expires_at)
      SELECT '${eventId}', id, 'active', 5000, now() + interval '1 hour' FROM person RETURNING id
    )
    INSERT INTO seat_claims (hold_id, seat_id)
    SELECT hold.id, seats.id FROM hold, seats WHERE event_id = '${eventId}' AND seat_number = ${seat}`);
}

/** Sells the first seats of an event, up to this number, to someone with an account. */
export function sellFirstSeats(eventId: string, seats: number, email: string) {
  sql(`
    WITH hold AS (
      INSERT INTO holds (event_id, user_id, status, total_cents, expires_at)
      SELECT '${eventId}', id, 'booked', ${seats * 5000}, now() FROM users WHERE email = '${email}' RETURNING *
    ), sold AS (
      SELECT id FROM seats WHERE event_id = '${eventId}' AND seat_number <= ${seats}
    ), claims AS (
      INSERT INTO seat_claims (hold_id, seat_id) SELECT hold.id, sold.id FROM hold, sold
    ), booking AS (
      INSERT INTO bookings (hold_id, event_id, user_id, status, total_cents)
      SELECT id, event_id, user_id, 'confirmed', total_cents FROM hold RETURNING id
    ), booked AS (
      INSERT INTO booking_seats (seat_id, booking_id) SELECT sold.id, booking.id FROM sold, booking
    )
    INSERT INTO tickets (seat_id, booking_id) SELECT sold.id, booking.id FROM sold, booking`);
}

/** Sells a seat to someone else. */
export function sellSeat(eventId: string, seat: number) {
  takeSeat(eventId, seat);
  sql(`
    WITH hold AS (
      UPDATE holds SET status = 'booked' WHERE id = (
        SELECT hold_id FROM seat_claims c JOIN seats s ON s.id = c.seat_id
        WHERE s.event_id = '${eventId}' AND s.seat_number = ${seat} AND c.live
      ) RETURNING *
    ), booking AS (
      INSERT INTO bookings (hold_id, event_id, user_id, status, total_cents)
      SELECT id, event_id, user_id, 'confirmed', total_cents FROM hold RETURNING id
    ), sold AS (
      INSERT INTO booking_seats (seat_id, booking_id)
      SELECT seats.id, booking.id FROM seats, booking WHERE event_id = '${eventId}' AND seat_number = ${seat}
    )
    INSERT INTO tickets (seat_id, booking_id)
    SELECT seats.id, booking.id FROM seats, booking WHERE event_id = '${eventId}' AND seat_number = ${seat}`);
}

/** Puts made-up people in line, because signing in that many would take minutes. */
export function fillQueue(eventId: string, people: number) {
  const script = `
    local now = redis.call('TIME')[1] * 1000
    for i = 1, ${people} do
      redis.call('ZADD', KEYS[1], now + i, 'person-' .. i)
      redis.call('ZADD', KEYS[2], now, 'person-' .. i)
    end`;
  compose("redis", "redis-cli", "EVAL", script, "2", `wr:{${eventId}}:queue`, `wr:{${eventId}}:seen`);
}

/** Has deleteEvents remove an event that a test created through the page. */
export const removeLater = (eventId: string) => events.push(eventId);

/** Removes them again, because they are in the local development database. */
export function deleteEvents() {
  for (const id of events.splice(0)) {
    const [title, venue] = sql(`SELECT title_id || ' ' || venue_id FROM events WHERE id = '${id}'`).split(" ");
    sql(`
      DELETE FROM tickets WHERE seat_id IN (SELECT id FROM seats WHERE event_id = '${id}');
      DELETE FROM booking_seats WHERE seat_id IN (SELECT id FROM seats WHERE event_id = '${id}');
      DELETE FROM bookings WHERE event_id = '${id}';
      DELETE FROM payments WHERE hold_id IN (SELECT id FROM holds WHERE event_id = '${id}');
      DELETE FROM seat_claims WHERE hold_id IN (SELECT id FROM holds WHERE event_id = '${id}');
      DELETE FROM holds WHERE event_id = '${id}';
      DELETE FROM seats WHERE event_id = '${id}';
      DELETE FROM sections WHERE event_id = '${id}';
      DELETE FROM events WHERE id = '${id}';
      DELETE FROM titles WHERE id = '${title}' AND NOT EXISTS (SELECT 1 FROM events WHERE title_id = '${title}');
      DELETE FROM venues WHERE id = '${venue}' AND NOT EXISTS (SELECT 1 FROM events WHERE venue_id = '${venue}')`);
  }
}

export function seatIds(eventId: string): number[] {
  return sql(`SELECT id FROM seats WHERE event_id = '${eventId}' ORDER BY seat_number`).split("\n").map(Number);
}

/** Ages the codes for this address, because nobody wants to wait 10 minutes. */
export function expireCodes(email: string) {
  sql(`UPDATE sign_in_codes SET expires_at = now() WHERE email = '${email}'`);
}
