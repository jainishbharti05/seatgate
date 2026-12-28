import { lazy, Suspense, useEffect, useMemo, useState } from "react";
import { serverNow, type Checkout, type Event, type Hold, type Section, type User } from "./api";
import { Artwork } from "./artwork";
import { Bar } from "./Bar";
import { count, countdown, dayAndTime, money } from "./format";
import { isOnSale } from "./listing";
import { SeatMap } from "./SeatMap";
import { SignInForm } from "./SignInForm";
import { TmdbCredit } from "./TmdbCredit";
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

  const paid = hold && (hold.status === "booked" || booking.authorized) ? hold : undefined;

  return (
    <>
      <Bar>
        {user && (
          <p className="account">
            {user.email} <button type="button" className="link" onClick={signOut}>Sign out</button>
          </p>
        )}
      </Bar>
      {loadError && <main className="page"><p role="alert">{loadError} <a href="/">See what is on</a></p></main>}
      {event && seatMap && paid && (
        <main className={`page paper-${event.category}`}>
          <BookedTicket event={event} hold={paid} sections={seatMap.sections} email={user?.email} onBuyMore={booking.buyMore} />
          <p className="notice" role="status">{notice}</p>
          {event.tmdb_id !== null && <TmdbCredit filmId={event.tmdb_id} />}
        </main>
      )}
      {event && seatMap && !paid && (
        <main className={`page event paper-${event.category}`}>
          <div className="event-title">
            <h1>{event.name}</h1>
            <p>
              {event.venue}, {event.city}, {dayAndTime(event.starts_at, event.time_zone)}.{" "}
              <a href={`/titles/${event.title_id}`}>Other times</a>
            </p>
          </div>
          <SeatMap
            sections={seatMap.sections}
            selected={selected}
            mine={mine}
            canChoose={!hold && !busy}
            onToggle={toggle}
          />
          <aside className="side" aria-label="Your seats">
            {hold ? (
              <HeldSeats
                hold={hold}
                checkout={booking.checkout}
                sections={seatMap.sections}
                busy={busy}
                onPay={booking.pay}
                onAuthorized={booking.onAuthorized}
                onRelease={booking.release}
              />
            ) : (
              <ChosenSeats
                sections={seatMap.sections}
                selected={selected}
                event={event}
                signedIn={user !== undefined}
                busy={busy}
                onHold={holdSeats}
              />
            )}
            <p className="notice" role="status">{notice}</p>
          </aside>
        </main>
      )}
      {event && seatMap && !paid && event.tmdb_id !== null && <div className="page"><TmdbCredit filmId={event.tmdb_id} /></div>}
    </>
  );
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

/** The whole ticket. Its stub is torn off once the seats are paid. */
function BookedTicket({ event, hold, sections, email, onBuyMore }: {
  event: Event;
  hold: Hold;
  sections: Section[];
  email: string | undefined;
  onBuyMore: () => void;
}) {
  const confirmed = hold.booking?.status === "confirmed";
  return (
    <>
      <h1>{confirmed ? "Booked. See you there!" : "Confirming your booking…"}</h1>
      <div className={confirmed ? "ticket pass torn" : "ticket pass"}>
        <div className="ticket-main">
          <Artwork of={event} />
          <h2>{event.name}</h2>
          <p>{event.venue}, {event.city}<br />{dayAndTime(event.starts_at, event.time_zone)}</p>
          <SeatList sections={sections} seatIds={new Set(hold.seat_ids)} totalCents={hold.total_cents} />
        </div>
        <div className="ticket-end">
          {confirmed ? (
            <>
              <p>Booking</p>
              <p className="big">{hold.booking!.id.slice(0, 8)}</p>
              <p>{count(hold.seat_ids.length, "seat")} paid.</p>
              <a className="action" href={`/orders/${hold.booking!.id}`}>Show your tickets</a>
            </>
          ) : (
            <p>Your card was accepted. This normally takes a few seconds, and sometimes up to a minute.</p>
          )}
        </div>
      </div>
      {confirmed && email && <p className="lead sent">The tickets are also on their way to {email}.</p>}
      {confirmed && (
        <p className="after">
          <button type="button" className="link" onClick={onBuyMore}>Buy more seats</button>
          <a href="/">See what else is on</a>
        </p>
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

function ChosenSeats({ sections, selected, event, signedIn, busy, onHold }: {
  sections: Section[];
  selected: ReadonlySet<number>;
  event: Event;
  signedIn: boolean;
  busy: boolean;
  onHold: (justSignedIn?: User) => void;
}) {
  const total = findSeats(sections, selected).reduce((sum, seat) => sum + seat.priceCents, 0);

  if (selected.size === 0) {
    return (
      <>
        <h2>Choose your seats</h2>
        {isOnSale(event, serverNow()) ? (
          <p>Pick up to {event.max_seats_per_hold} on the map. Dark seats are taken. Nobody else can take yours while you hold them.</p>
        ) : (
          <p>The sale opens {dayAndTime(event.sale_starts_at, event.time_zone)}. Until then you can look around.</p>
        )}
      </>
    );
  }
  const holdThem = `Hold ${count(selected.size, "seat")}`;
  return (
    <>
      <h2>{count(selected.size, "seat")} chosen</h2>
      <SeatList sections={sections} seatIds={selected} totalCents={total} />
      {selected.size === event.max_seats_per_hold && <p>That is the most one person can hold.</p>}
      {signedIn ? (
        <button type="button" className="action" disabled={busy} onClick={() => onHold()}>
          {busy ? "Holding…" : holdThem}
        </button>
      ) : (
        <SignInForm
          why="We send you a 6-digit code. Your seats are held once you enter it."
          action={holdThem}
          busy={busy}
          onSignedIn={onHold}
        />
      )}
    </>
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
