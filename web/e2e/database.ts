import { execFileSync } from "node:child_process";

function sql(statement: string): string {
  return execFileSync(
    "docker",
    ["compose", "-f", "../deploy/compose.yaml", "exec", "-T", "postgres",
      "psql", "-U", "seatgate", "-d", "seatgate", "-v", "ON_ERROR_STOP=1", "-qtA", "-c", statement],
    { encoding: "utf8" },
  ).trim();
}

const events: string[] = [];

/** Creates an event with one row of ten seats and returns its id. */
export function newEvent(holdSeconds: number, paymentSeconds = 600, admitPerMinute = 6000): string {
  const eventId = sql(`
    WITH event AS (
      INSERT INTO events (name, venue, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute, hold_seconds, payment_seconds)
      VALUES ('Browser test', 'Hall', now() + interval '1 day', now(), now(), ${admitPerMinute}, ${holdSeconds}, ${paymentSeconds}) RETURNING id
    ), section AS (
      INSERT INTO sections (event_id, name, price_cents, position)
      SELECT id, 'Floor', 5000, 1 FROM event RETURNING id, event_id
    ), new_seats AS (
      INSERT INTO seats (event_id, section_id, row_label, seat_number)
      SELECT event_id, id, 'A', n FROM section, generate_series(1, 10) n
    )
    SELECT id FROM event`);
  events.push(eventId);
  return eventId;
}

export function setRate(eventId: string, admitPerMinute: number) {
  sql(`UPDATE events SET admit_per_minute = ${admitPerMinute} WHERE id = '${eventId}'`);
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

/** Removes them again, because they are in the local development database. */
export function deleteEvents() {
  for (const id of events.splice(0)) {
    sql(`
      DELETE FROM booking_seats WHERE seat_id IN (SELECT id FROM seats WHERE event_id = '${id}');
      DELETE FROM bookings WHERE event_id = '${id}';
      DELETE FROM payments WHERE hold_id IN (SELECT id FROM holds WHERE event_id = '${id}');
      DELETE FROM seat_claims WHERE hold_id IN (SELECT id FROM holds WHERE event_id = '${id}');
      DELETE FROM holds WHERE event_id = '${id}';
      DELETE FROM seats WHERE event_id = '${id}';
      DELETE FROM sections WHERE event_id = '${id}';
      DELETE FROM events WHERE id = '${id}'`);
  }
}

export function seatIds(eventId: string): number[] {
  return sql(`SELECT id FROM seats WHERE event_id = '${eventId}' ORDER BY seat_number`).split("\n").map(Number);
}
