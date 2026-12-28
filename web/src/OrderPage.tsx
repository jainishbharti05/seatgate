import { useCallback, useEffect } from "react";
import { api, type Order, type OrderedSeat } from "./api";
import { Artwork } from "./artwork";
import { count, dateTime, dayAndTime, money } from "./format";
import { MyPage, useMine } from "./MyPage";
import { TmdbCredit } from "./TmdbCredit";

const CONFIRMING_POLL_MS = 2000;

/** One order with a ticket for each seat. The link in the email leads here. */
export function OrderPage({ orderId }: { orderId: string }) {
  const mine = useMine(useCallback(() => api.getOrder(orderId), [orderId]));
  const { data: order, user, reload } = mine;

  useEffect(() => {
    document.title = order ? `Tickets for ${order.event.name} | SeatGate` : "Your tickets | SeatGate";
    if (order?.status !== "pending_capture") return;
    const timer = setTimeout(reload, CONFIRMING_POLL_MS);
    return () => clearTimeout(timer);
  }, [order, reload]);

  return (
    <MyPage
      mine={mine}
      title="Your tickets"
      why="Use the one you booked with. We send you a 6-digit code."
      action="Show my tickets"
      missing="This account has no such order. If you booked with another email, sign out and use that one."
      paper={order && `paper-${order.event.category}`}
    >
      {order && (
        <>
          <h1>{order.event.name}</h1>
          <p className="lead">
            {order.event.venue}, {order.event.city}<br />
            {dayAndTime(order.event.starts_at, order.event.time_zone)}
          </p>
          <Explanation order={order} />
          <ul className="tickets">
            {order.seats.map((seat) => seat.ticket && <li key={seat.id}><SeatTicket order={order} seat={seat} /></li>)}
          </ul>
          {order.status === "confirmed" && (
            <p className="lead">
              {count(order.seats.length, "seat")}, {money(order.total_cents)} paid on {dateTime(order.created_at)}.
              {user && ` The tickets were also sent to ${user.email}.`}
            </p>
          )}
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
  }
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
