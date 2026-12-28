import { useCallback, useEffect } from "react";
import { api } from "../../api/shop";
import type { Order } from "../../api/types";
import { TmdbCredit } from "../../components/TmdbCredit";
import { money } from "../../lib/money";
import { paths } from "../../lib/paths";
import { count } from "../../lib/text";
import { dateTime, dayAndTime } from "../../lib/time";
import { usePageTitle } from "../../lib/usePageTitle";
import { MyPage } from "../account/MyPage";
import { useMine } from "../account/useMine";
import { CancelledOrder } from "./CancelledOrder";
import { CancelOrder } from "./CancelOrder";
import { SeatTicket } from "./SeatTicket";

const POLL_MS = 2000;

/** Something is still happening to the money, and the page should show the end of it. */
const isUnfinished = (order: Order) => order.status === "pending_capture" || order.refund === "pending";

/** One order with a ticket for each seat. The link in the email leads here. */
export function OrderPage({ orderId }: { orderId: string }) {
  const mine = useMine(useCallback(() => api.getOrder(orderId), [orderId]));
  const { data: order, user, reload } = mine;

  usePageTitle(order ? `Tickets for ${order.event.name}` : "Your tickets");
  useEffect(() => {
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
          {order.status === "canceled" && <CancelledOrder order={order} />}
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
          <p className="after"><a href={paths.orders}>All your orders</a></p>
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
