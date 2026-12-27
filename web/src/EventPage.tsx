import { lazy, Suspense, useEffect, useMemo, useState, type FormEvent } from "react";
import { serverNow, type Checkout, type Hold, type Section } from "./api";
import type { Place } from "./admission";
import { count, countdown, dateTime, money } from "./format";
import { SeatMap } from "./SeatMap";
import { useBooking } from "./useBooking";

// Stripe's code is loaded only when someone pays. Without a key, as after
// `make up`, a form for our own stand-in takes its place.
const CardForm = import.meta.env.VITE_STRIPE_PUBLISHABLE_KEY
  ? lazy(() => import("./StripeForm"))
  : lazy(() => import("./PracticeForm"));

const NO_SEATS: ReadonlySet<number> = new Set();

export function EventPage({ eventId }: { eventId: string }) {
  const booking = useBooking(eventId);
  const { event, seatMap, loadError, user, selected, hold, notice, busy, toggle, holdSeats, signOut } = booking;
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
            {hold?.status === "booked" || (hold && booking.authorized) ? (
              <BookedSeats hold={hold} sections={seatMap.sections} onBuyMore={booking.buyMore} />
            ) : hold ? (
              <HeldSeats
                hold={hold}
                checkout={booking.checkout}
                sections={seatMap.sections}
                busy={busy}
                onPay={booking.pay}
                onAuthorized={booking.onAuthorized}
                onRelease={booking.release}
              />
            ) : booking.place ? (
              <InLine place={booking.place} onLeave={booking.leaveQueue} />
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

function InLine({ place, onLeave }: { place: Place; onLeave: () => void }) {
  return (
    <>
      <h2>{place.position ? `You are number ${place.position} in line` : "Joining the line…"}</h2>
      <p>{waitText(place)}</p>
      <p>Keep this page open. Your seats are held as soon as it's your turn, unless someone else takes them first.</p>
      <button type="button" className="action secondary" onClick={onLeave}>Leave the line</button>
    </>
  );
}

function waitText({ position, estimatedWaitSeconds: seconds, reconnecting }: Place): string {
  if (reconnecting) return position ? "Reconnecting. Your place is saved." : "The waiting room isn't answering. Trying again…";
  if (seconds === undefined) return "Nobody is being let in right now.";
  return seconds < 60 ? "Less than a minute to go." : `About ${count(Math.ceil(seconds / 60), "minute")} to go.`;
}

function HeldSeats({ hold, checkout, sections, busy, onPay, onAuthorized, onRelease }: {
  hold: Hold;
  checkout: Checkout | undefined;
  sections: Section[];
  busy: boolean;
  onPay: () => void;
  onAuthorized: () => void;
  onRelease: () => void;
}) {
  return (
    <>
      <h2>{count(hold.seat_ids.length, "seat")} held for you</h2>
      <Countdown until={hold.expires_at} />
      <SeatList sections={sections} seatIds={new Set(hold.seat_ids)} totalCents={hold.total_cents} />
      {hold.status === "paying" && checkout ? (
        <Suspense fallback={<p>Loading the card form…</p>}>
          <CardForm clientSecret={checkout.client_secret} amountCents={checkout.amount_cents} onAuthorized={onAuthorized} />
        </Suspense>
      ) : (
        <button type="button" className="action" disabled={busy} onClick={onPay}>
          {busy ? "One moment…" : "Go to payment"}
        </button>
      )}
      <button type="button" className="action secondary" disabled={busy} onClick={onRelease}>
        Release seats
      </button>
    </>
  );
}

function BookedSeats({ hold, sections, onBuyMore }: { hold: Hold; sections: Section[]; onBuyMore: () => void }) {
  const confirmed = hold.booking?.status === "confirmed";
  return (
    <>
      <h2>{confirmed ? "Booked. See you there!" : "Confirming your booking…"}</h2>
      <p>
        {confirmed
          ? `${count(hold.seat_ids.length, "seat")} paid. Your booking number is ${hold.booking!.id.slice(0, 8)}.`
          : "Your card was accepted. This normally takes a few seconds, and sometimes up to a minute."}
      </p>
      <SeatList sections={sections} seatIds={new Set(hold.seat_ids)} totalCents={hold.total_cents} />
      {confirmed && (
        <button type="button" className="action secondary" onClick={onBuyMore}>Buy more seats</button>
      )}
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
