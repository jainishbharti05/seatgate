import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react";
import { serverNow, type Checkout, type Event, type Hold, type Section } from "./api";
import { Artwork } from "./artwork";
import { Bar } from "./Bar";
import { CARD_FORM_ERROR } from "./cardForm";
import { ErrorBoundary } from "./ErrorBoundary";
import { count, countdown, dayAndTime, money, price, seatNumbers } from "./format";
import { isOnSale } from "./listing";
import { SeatMap } from "./SeatMap";
import { SignInForm } from "./SignInForm";
import { TmdbCredit } from "./TmdbCredit";
import { useBooking, type Wish } from "./useBooking";

// Stripe's code is loaded only when someone pays. Without a key, as after
// `make up`, a form for our own stand-in takes its place.
const CardForm = import.meta.env.VITE_STRIPE_PUBLISHABLE_KEY
  ? lazy(() => import("./StripeForm"))
  : lazy(() => import("./PracticeForm"));

type Booking = ReturnType<typeof useBooking>;

const NO_SEATS: ReadonlySet<number> = new Set();

export function EventPage({ eventId }: { eventId: string }) {
  const booking = useBooking(eventId);
  const { event, seatMap, loadError, user, selected, hold, notice, busy, toggle, signOut } = booking;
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
            found={booking.found}
            onToggle={toggle}
          />
          <aside className={hold ? "side side-held" : "side"} aria-label="Your seats">
            {hold ? (
              <HeldSeats
                hold={hold}
                event={event}
                email={user?.email}
                checkout={booking.checkout}
                sections={seatMap.sections}
                busy={busy}
                onPay={booking.pay}
                onAuthorized={booking.onAuthorized}
                onRelease={booking.release}
              />
            ) : (
              <ChosenSeats booking={booking} event={event} sections={seatMap.sections} />
            )}
            <p className="notice" role="status">{notice}</p>
          </aside>
        </main>
      )}
      {event && seatMap && !paid && event.tmdb_id !== null && <div className="page"><TmdbCredit filmId={event.tmdb_id} /></div>}
    </>
  );
}

function HeldSeats({ hold, event, email, checkout, sections, busy, onPay, onAuthorized, onRelease }: {
  hold: Hold;
  event: Event;
  email: string | undefined;
  checkout: Checkout | undefined;
  sections: Section[];
  busy: boolean;
  onPay: () => void;
  onAuthorized: () => void;
  onRelease: () => void;
}) {
  // On a phone this comes above the seat map, and the visitor may be further down.
  const top = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    // Newer browsers return a promise here, which React must not get as a cleanup.
    top.current!.scrollIntoView({ block: "nearest" });
  }, []);

  return (
    <>
      <h2 ref={top}>{count(hold.seat_ids.length, "seat")} held for you</h2>
      <Countdown until={hold.expires_at} />
      <section aria-label="Your order">
        <div className="summary">
          <div>
            <h3>{event.name}</h3>
            <p>{event.venue}, {event.city}<br />{dayAndTime(event.starts_at, event.time_zone)}</p>
          </div>
          <div>
            <SeatList sections={sections} seatIds={new Set(hold.seat_ids)} />
          </div>
        </div>
        <p className="terms">
          No fees come on top. {email && <>The tickets go to <span className="sent-to">{email}</span>. </>}
          {serverNow() < Date.parse(event.cancel_until)
            ? `You can cancel the whole order until ${dayAndTime(event.cancel_until, event.time_zone)} and get your money back.`
            : "It is less than 24 hours to the start, so once paid, the order can’t be cancelled."}
        </p>
      </section>
      {hold.status === "paying" && checkout ? (
        <ErrorBoundary fallback={<p className="card-error" role="alert">{CARD_FORM_ERROR}</p>}>
          <Suspense fallback={<p>Loading the card form…</p>}>
            <CardForm clientSecret={checkout.client_secret} amountCents={checkout.amount_cents} onAuthorized={onAuthorized} />
          </Suspense>
        </ErrorBoundary>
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
          <SeatList sections={sections} seatIds={new Set(hold.seat_ids)} />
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

function ChosenSeats({ booking, event, sections }: { booking: Booking; event: Event; sections: Section[] }) {
  const { selected, user, busy, booked, maxSeats, found } = booking;
  const heading = useRef<HTMLHeadingElement>(null);
  // The button that found the seats is gone, so the focus goes to the result.
  useEffect(() => {
    if (found) heading.current!.focus({ preventScroll: true });
  }, [found]);

  if (selected.size === 0) return <NothingChosen booking={booking} event={event} sections={sections} />;

  const holdThem = `Hold ${count(selected.size, "seat")}`;
  return (
    <>
      <h2 ref={heading} tabIndex={-1}>{count(selected.size, "seat")} chosen</h2>
      <SeatList sections={sections} seatIds={selected} />
      <p className="choose-again">
        {found && <button type="button" className="link" disabled={busy} onClick={() => booking.findSeats(found)}>Find others</button>}
        <button type="button" className="link" disabled={busy} onClick={booking.startAgain}>Start again</button>
      </p>
      {selected.size >= maxSeats && (
        <p className="at-most">
          {maxSeats < event.max_seats_per_hold ? `With the ${booked} you have, that is the most for one person.` : "That is the most one person can hold."}
        </p>
      )}
      {user ? (
        <button type="button" className="action" disabled={busy} onClick={() => booking.holdSeats()}>
          {busy ? "One moment…" : holdThem}
        </button>
      ) : (
        <SignInForm
          why="We send you a 6-digit code. Your seats are held once you enter it."
          action={holdThem}
          busy={busy}
          onSignedIn={booking.holdSeats}
        />
      )}
    </>
  );
}

/** Becomes true by itself, for someone who has the page open when the sale starts. */
function useOnSale(event: Event): boolean {
  const [onSale, setOnSale] = useState(() => isOnSale(event, serverNow()));
  useEffect(() => {
    if (onSale) return;
    const timer = setInterval(() => setOnSale(isOnSale(event, serverNow())), 1000);
    return () => clearInterval(timer);
  }, [event, onSale]);
  return onSale;
}

function NothingChosen({ booking, event, sections }: { booking: Booking; event: Event; sections: Section[] }) {
  const { booked, maxSeats } = booking;
  const onSale = useOnSale(event);
  if (booked > 0 && maxSeats === 0) {
    return (
      <>
        <h2>You have {count(booked, "seat")} for this show</h2>
        <p>That is the most one person can have.</p>
        <a className="action spaced" href="/orders">Show your tickets</a>
      </>
    );
  }
  if (!onSale) {
    return (
      <>
        <h2>Choose your seats</h2>
        <p>The sale opens {dayAndTime(event.sale_starts_at, event.time_zone)}. Until then you can look around.</p>
      </>
    );
  }
  return (
    <>
      <h2>Choose your seats</h2>
      <p>
        {booked > 0
          ? `You have ${count(booked, "seat")} for this show, so you can pick up to ${maxSeats} more on the map.`
          : `Pick up to ${maxSeats} on the map. Dark seats are taken.`}
      </p>
      <SeatFinder sections={sections} most={maxSeats} busy={booking.busy} onFind={booking.findSeats} wish={booking.wish} onWish={booking.setWish} />
    </>
  );
}

/** Says how many seats, and gets them side by side. */
function SeatFinder({ sections, most, busy, wish, onWish, onFind }: {
  sections: Section[];
  most: number;
  busy: boolean;
  wish: Wish;
  onWish: (wish: Wish) => void;
  onFind: (wish: Wish) => void;
}) {
  const seats = Math.min(wish.count, most);
  return (
    <form
      className="finder"
      onSubmit={(e) => {
        e.preventDefault();
        onFind({ ...wish, count: seats });
      }}
    >
      <fieldset>
        <legend>Or let us find seats side by side</legend>
        <div className="how-many">
          {Array.from({ length: most }, (_, i) => i + 1).map((n) => (
            <label key={n} className={n <= seats ? "punched" : undefined}>
              <input type="radio" name="count" aria-label={count(n, "seat")} checked={n === seats} onChange={() => onWish({ ...wish, count: n })} />
              <span>{n}</span>
            </label>
          ))}
        </div>
      </fieldset>
      <div className="finder-end">
        {sections.length > 1 && (
          <select aria-label="Where" value={wish.sectionId ?? ""} onChange={(e) => onWish({ ...wish, sectionId: Number(e.target.value) || undefined })}>
            <option value="">Anywhere</option>
            {sections.map((section) => (
              <option key={section.id} value={section.id}>{section.name}, {price(section.price_cents)}</option>
            ))}
          </select>
        )}
        <button type="submit" className="action" disabled={busy}>{busy ? "Looking…" : `Find ${count(seats, "seat")}`}</button>
      </div>
    </form>
  );
}

/** One line for all seats in a row, and the total. */
function SeatList({ sections, seatIds }: { sections: Section[]; seatIds: ReadonlySet<number> }) {
  const rows = sections.flatMap((section) =>
    section.rows.flatMap((row) => {
      const numbers = row.seats.filter((seat) => seatIds.has(seat.id)).map((seat) => seat.number);
      return numbers.length > 0 ? [{ section, label: row.label, numbers }] : [];
    }),
  );
  const total = rows.reduce((sum, { section, numbers }) => sum + numbers.length * section.price_cents, 0);
  return (
    <dl className="seat-list">
      {rows.map(({ section, label, numbers }) => (
        <div key={`${section.id} ${label}`}>
          <dt>
            Row {label}, {seatNumbers(numbers)}
            <span>{section.name}, {numbers.length > 1 && `${numbers.length} × `}{money(section.price_cents)}</span>
          </dt>
          <dd>{money(numbers.length * section.price_cents)}</dd>
        </div>
      ))}
      <div className="total">
        <dt>Total</dt>
        <dd>{money(total)}</dd>
      </div>
    </dl>
  );
}
