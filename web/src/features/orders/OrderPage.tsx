import { useCallback, useEffect } from "react";
import { serverNow } from "../../api/serverClock";
import { api } from "../../api/shop";
import type { Order } from "../../api/types";
import { TmdbCredit } from "../../components/TmdbCredit";
import { money } from "../../lib/money";
import { paths } from "../../lib/paths";
import { count } from "../../lib/text";
import { dateTime, dayAndTime, longDayOrToday } from "../../lib/time";
import { usePageTitle } from "../../lib/usePageTitle";
import { inColourOf } from "../../pictures/colours";
import { MyPage } from "../account/MyPage";
import { useMine } from "../account/useMine";
import { CancelledOrder } from "./CancelledOrder";
import { CancelOrder } from "./CancelOrder";
import styles from "./OrderPage.module.css";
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
    >
      {order && (
        <div className={styles.order} {...inColourOf(order.event)}>
          <OrderHeading order={order} />
          {order.status === "canceled" && <CancelledOrder order={order} />}
          {order.status === "confirmed" && (
            <>
              <Tickets order={order} />
              <p className="prose">
                {count(order.seats.length, "seat")}, {money(order.total_cents)} paid on {dateTime(order.created_at)}.
                {user && ` The tickets were also sent to ${user.email}.`}
              </p>
              <CancelOrder order={order} onChange={reload} />
            </>
          )}
          <p><a className="link" href={paths.orders}>All your tickets</a></p>
          {order.event.tmdb_id !== null && <TmdbCredit filmId={order.event.tmdb_id} />}
        </div>
      )}
    </MyPage>
  );
}

/** Looks forward to the show while there is one to go to. */
function OrderHeading({ order }: { order: Order }) {
  const { name, venue, city, starts_at, time_zone } = order.event;
  const now = serverNow();
  if (order.status === "confirmed" && Date.parse(starts_at) > now) {
    const when = longDayOrToday(starts_at, time_zone, now);
    return (
      <div>
        <h1>See you {when === "today" ? when : `on ${when}`}</h1>
        <Explanation order={order} />
      </div>
    );
  }
  return (
    <div>
      <h1>{name}</h1>
      <p className="quiet">{venue}, {city}, {dayAndTime(starts_at, time_zone)}</p>
      <Explanation order={order} />
    </div>
  );
}

/** Next to each other, and they stop one by one when someone swipes. */
function Tickets({ order }: { order: Order }) {
  const seats = order.seats.filter((seat) => seat.ticket);
  return (
    // Not every browser lets the keyboard scroll it without this.
    // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex
    <ul className={styles.tickets} tabIndex={0} aria-label={count(seats.length, "ticket")}>
      {seats.map((seat, i) => (
        <li key={seat.id}><SeatTicket order={order} seat={seat} position={`Ticket ${i + 1} of ${seats.length}`} /></li>
      ))}
    </ul>
  );
}

function Explanation({ order }: { order: Order }) {
  switch (order.status) {
    case "confirmed":
      return <p className="prose">Show a QR code at the entrance. Each one lets one person in, once.</p>;
    case "pending_capture":
      return <p className="prose" role="status">Your payment is being confirmed. The tickets appear here in a moment.</p>;
    case "capture_failed":
      return <p className="prose">The payment could not be completed, so the seats were released. You have not been charged.</p>;
    case "canceled":
      return <p className="prose">You cancelled this order on {dateTime(order.canceled_at!)}. Its tickets no longer work.</p>;
  }
}
