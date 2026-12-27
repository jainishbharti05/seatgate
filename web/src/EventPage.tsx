import { useEffect, useMemo, useState, type FormEvent } from "react";
import { serverNow, type Hold, type Section } from "./api";
import { count, countdown, dateTime, money } from "./format";
import { SeatMap } from "./SeatMap";
import { useBooking } from "./useBooking";

const NO_SEATS: ReadonlySet<number> = new Set();

export function EventPage({ eventId }: { eventId: string }) {
  const { event, seatMap, loadError, user, selected, hold, notice, busy, toggle, holdSeats, release, signOut } =
    useBooking(eventId);
  const mine = useMemo(() => (hold ? new Set(hold.seat_ids) : NO_SEATS), [hold]);

  useEffect(() => {
    if (event) document.title = `${event.name} | SeatGate`;
  }, [event]);

  return (
    <>
      <header className="bar">
        <a className="wordmark" href="/">SeatGate</a>
        {user && (
          <p className="account">
            {user.email} <button type="button" className="link" onClick={signOut}>Sign out</button>
          </p>
        )}
      </header>
      {loadError && <p className="load-error" role="alert">{loadError}</p>}
      {event && seatMap && (
        <main className="event">
          <div className="event-title">
            <h1>{event.name}</h1>
            <p>{event.venue}, {dateTime(event.starts_at)}</p>
          </div>
          <SeatMap
            sections={seatMap.sections}
            selected={selected}
            mine={mine}
            canChoose={!hold && !busy}
            onToggle={toggle}
          />
          <aside className="ticket" aria-label="Your seats">
            {hold ? (
              <HeldSeats hold={hold} sections={seatMap.sections} busy={busy} onRelease={release} />
            ) : (
              <ChosenSeats
                sections={seatMap.sections}
                selected={selected}
                maxSeats={event.max_seats_per_hold}
                signedIn={user !== undefined}
                busy={busy}
                onHold={holdSeats}
              />
            )}
            <p className="notice" role="status">{notice}</p>
          </aside>
        </main>
      )}
    </>
  );
}

function HeldSeats({ hold, sections, busy, onRelease }: {
  hold: Hold;
  sections: Section[];
  busy: boolean;
  onRelease: () => void;
}) {
  return (
    <>
      <h2>{count(hold.seat_ids.length, "seat")} held for you</h2>
      <Countdown until={hold.expires_at} />
      <SeatList sections={sections} seatIds={new Set(hold.seat_ids)} totalCents={hold.total_cents} />
      <button type="button" className="action secondary" disabled={busy} onClick={onRelease}>
        Release seats
      </button>
    </>
  );
}

function Countdown({ until }: { until: string }) {
  const [now, setNow] = useState(serverNow);
  useEffect(() => {
    const timer = setInterval(() => setNow(serverNow()), 250);
    return () => clearInterval(timer);
  }, []);
  const left = Date.parse(until) - now;
  return (
    <p className={left < 60_000 ? "countdown countdown-low" : "countdown"} role="timer" aria-label="Time left">
      {countdown(left)}
    </p>
  );
}

function ChosenSeats({ sections, selected, maxSeats, signedIn, busy, onHold }: {
  sections: Section[];
  selected: ReadonlySet<number>;
  maxSeats: number;
  signedIn: boolean;
  busy: boolean;
  onHold: (email?: string) => void;
}) {
  const [email, setEmail] = useState("");
  const total = findSeats(sections, selected).reduce((sum, seat) => sum + seat.priceCents, 0);

  function submit(e: FormEvent) {
    e.preventDefault();
    onHold(signedIn ? undefined : email);
  }

  if (selected.size === 0) {
    return (
      <>
        <h2>Choose your seats</h2>
        <p>Pick up to {maxSeats} on the map. Grey seats are taken. Nobody else can take them while you hold them.</p>
      </>
    );
  }
  return (
    <form onSubmit={submit}>
      <h2>{count(selected.size, "seat")} chosen</h2>
      <SeatList sections={sections} seatIds={selected} totalCents={total} />
      {selected.size === maxSeats && <p>That is the most one person can hold.</p>}
      {!signedIn && (
        <label className="field">
          Your email
          <input
            type="email"
            name="email"
            autoComplete="email"
            required
            maxLength={254}
            value={email}
            onChange={(e) => setEmail(e.target.value)}
          />
        </label>
      )}
      <button type="submit" className="action" disabled={busy}>
        {busy ? "Holding…" : `Hold ${count(selected.size, "seat")}`}
      </button>
    </form>
  );
}

function SeatList({ sections, seatIds, totalCents }: {
  sections: Section[];
  seatIds: ReadonlySet<number>;
  totalCents: number;
}) {
  return (
    <dl className="seat-list">
      {findSeats(sections, seatIds).map((seat) => (
        <div key={seat.id}>
          <dt>{seat.section}, row {seat.row}, seat {seat.number}</dt>
          <dd>{money(seat.priceCents)}</dd>
        </div>
      ))}
      <div className="total">
        <dt>Total</dt>
        <dd>{money(totalCents)}</dd>
      </div>
    </dl>
  );
}

function findSeats(sections: Section[], ids: ReadonlySet<number>) {
  return sections.flatMap((section) =>
    section.rows.flatMap((row) =>
      row.seats
        .filter((seat) => ids.has(seat.id))
        .map((seat) => ({
          id: seat.id,
          number: seat.number,
          row: row.label,
          section: section.name,
          priceCents: section.price_cents,
        })),
    ),
  );
}
