import { useCallback, useEffect, useRef, useState } from "react";
import { api, ApiError, isUnanswered, serverNow, type Order, type OrderedSeat } from "./api";
import { Artwork } from "./artwork";
import { count, dateTime, dayAndTime, money, seatNumbers } from "./format";
import { MyPage, useMine } from "./MyPage";
import { TmdbCredit } from "./TmdbCredit";

const POLL_MS = 2000;

/** Something is still happening to the money, and the page should show the end of it. */
const isUnfinished = (order: Order) => order.status === "pending_capture" || order.refund === "pending";

/** One order with a ticket for each seat. The link in the email leads here. */
export function OrderPage({ orderId }: { orderId: string }) {
  const mine = useMine(useCallback(() => api.getOrder(orderId), [orderId]));
  const { data: order, user, reload } = mine;

  useEffect(() => {
    document.title = order ? `Tickets for ${order.event.name} | SeatGate` : "Your tickets | SeatGate";
    if (!order || !isUnfinished(order)) return;
    const timer = setTimeout(reload, POLL_MS);
    return () => clearTimeout(timer);
  }, [order, reload]);

  return (
    <MyPage
      mine={mine}
      title="Your tickets"
      why="Use the one you booked with. We send you a 6-digit code."
      action="Show my tickets"
      missing="This account has no such order. If you booked with another email, sign out and use that one."
      paper={order && (order.status === "canceled" ? "paper-plain" : `paper-${order.event.category}`)}
    >
      {order && (
        <>
          <h1>{order.event.name}</h1>
          <p className="lead">
            {order.event.venue}, {order.event.city}<br />
            {dayAndTime(order.event.starts_at, order.event.time_zone)}
          </p>
          <Explanation order={order} />
          {order.status === "canceled" && <CancelledTicket order={order} />}
          <ul className="tickets">
            {order.seats.map((seat) => seat.ticket && <li key={seat.id}><SeatTicket order={order} seat={seat} /></li>)}
          </ul>
          {order.status === "confirmed" && (
            <p className="lead">
              {count(order.seats.length, "seat")}, {money(order.total_cents)} paid on {dateTime(order.created_at)}.
              {user && ` The tickets were also sent to ${user.email}.`}
            </p>
          )}
          {order.status === "confirmed" && <CancelOrder order={order} onChange={reload} />}
          <p className="after"><a href="/orders">All your orders</a></p>
          {order.event.tmdb_id !== null && <TmdbCredit filmId={order.event.tmdb_id} />}
        </>
      )}
    </MyPage>
  );
}

function Explanation({ order }: { order: Order }) {
  switch (order.status) {
    case "confirmed":
      return <p className="lead">Show a QR code at the entrance. Each one lets one person in, once.</p>;
    case "pending_capture":
      return <p className="lead" role="status">Your payment is being confirmed. The tickets appear here in a moment.</p>;
    case "capture_failed":
      return <p className="lead">The payment could not be completed, so the seats were released. You have not been charged.</p>;
    case "canceled":
      return <p className="lead">You cancelled this order on {dateTime(order.canceled_at!)}. Its tickets no longer work.</p>;
  }
}

/** What is left of the order: which seats they were, and where the money is. */
function CancelledTicket({ order }: { order: Order }) {
  const rows = Map.groupBy(order.seats, (seat) => `${seat.section}, row ${seat.row}`);
  return (
    <article className="ticket pass" aria-label="Cancelled order">
      <div className="ticket-main">
        <Artwork of={order.event} />
        <h2>{count(order.seats.length, "seat")} given back</h2>
        {[...rows].map(([row, seats]) => <p key={row}>{row}, {seatNumbers(seats.map((s) => s.number))}</p>)}
      </div>
      <div className="ticket-end" role="status">
        {order.refund === undefined ? (
          <p>Nothing was paid, so there is no refund.</p>
        ) : (
          <>
            <p>{order.refund === "done" ? "Refunded" : "Refund on its way"}</p>
            <p className="big">{money(order.total_cents)}</p>
            <p>It can take 5 to 10 business days to show on your card.</p>
          </>
        )}
      </div>
    </article>
  );
}

/** Asks once more before it cancels, because there is no way back. */
function CancelOrder({ order, onChange }: { order: Order; onChange: () => Promise<void> }) {
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [refusal, setRefusal] = useState<string>();
  const question = useRef<HTMLHeadingElement>(null);
  // The button that was just pressed is gone, so the focus goes to the question.
  useEffect(() => {
    if (asking) question.current!.focus();
  }, [asking]);

  const until = dayAndTime(order.event.cancel_until, order.event.time_zone);
  if (serverNow() >= Date.parse(order.event.cancel_until)) {
    return <p className="lead">This order could be cancelled until {until}.</p>;
  }

  async function cancel() {
    setBusy(true);
    setRefusal(undefined);
    try {
      await api.cancelOrder(order.id);
      await onChange();
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) return void onChange(); // signs them in again
      setRefusal(isUnanswered(error) ? "The server didn’t answer. Try again. Doing it twice changes nothing." : (error as Error).message);
    }
    setBusy(false);
  }

  const seats = order.seats.length;
  return (
    <section className="cancel" aria-labelledby="cancel-title">
      {asking ? (
        <>
          <h2 id="cancel-title" ref={question} tabIndex={-1}>Cancel {seats === 1 ? "this seat" : `all ${seats} seats`}?</h2>
          <p>The tickets stop working at once, and {money(order.total_cents)} goes back to your card. You can’t undo this.</p>
          <div className="choice">
            <button type="button" className="action" disabled={busy} onClick={cancel}>{busy ? "Cancelling…" : "Cancel the order"}</button>
            <button type="button" className="action secondary" disabled={busy} onClick={() => setAsking(false)}>Keep my tickets</button>
          </div>
        </>
      ) : (
        <>
          <h2 id="cancel-title">Can’t make it?</h2>
          <p>
            You can cancel until {until} and get all your money back.
            {seats > 1 && " All seats of the order go back together."}
          </p>
          <button type="button" className="link" onClick={() => setAsking(true)}>Cancel this order</button>
        </>
      )}
      <p className="card-error" role="alert">{refusal}</p>
    </section>
  );
}

/** The stub that is torn off at the entrance has the QR code. */
function SeatTicket({ order: { event }, seat }: { order: Order; seat: OrderedSeat }) {
  const { code, qr } = seat.ticket!;
  const place = `Row ${seat.row}, seat ${seat.number}`;
  return (
    <article className="ticket pass admit" aria-label={`Ticket for ${seat.section}, ${place}`}>
      <div className="ticket-main">
        <Artwork of={event} />
        <h2>{place}</h2>
        <p>{seat.section}</p>
        {/* Again on each ticket, because people send screenshots of single ones. */}
        <p className="admit-show">{event.name}<br />{event.venue}, {dayAndTime(event.starts_at, event.time_zone)}</p>
      </div>
      <div className="ticket-end">
        <QrCode rows={qr} label={`QR code for ${place}`} />
        <p className="ticket-code">{code.match(/.{4}/g)!.join(" ")}</p>
      </div>
    </article>
  );
}

const EDGE = 4; // squares, which scanners need

/** Always black on white, because many scanners can't read the opposite. */
function QrCode({ rows, label }: { rows: string[]; label: string }) {
  const size = rows.length + 2 * EDGE;
  const squares = rows
    .flatMap((row, y) => [...row.matchAll(/1+/g)].map((run) => `M${run.index} ${y}h${run[0].length}v1h-${run[0].length}z`))
    .join("");
  return (
    <svg className="qr" viewBox={`${-EDGE} ${-EDGE} ${size} ${size}`} role="img" aria-label={label} shapeRendering="crispEdges">
      <path fill="#fff" d={`M${-EDGE} ${-EDGE}h${size}v${size}h-${size}z`} />
      <path fill="#000" d={squares} />
    </svg>
  );
}
