import { useEffect } from "react";
import { api, serverNow, type Order } from "./api";
import { Artwork } from "./artwork";
import { count, dayAndTime } from "./format";
import { MyPage, useMine } from "./MyPage";
import { TmdbCredit } from "./TmdbCredit";

/** Late people still need their ticket, so a show is over only some hours after its start. */
const OVER_AFTER_MS = 4 * 60 * 60 * 1000;

const isOver = (order: Order) => Date.parse(order.event.starts_at) + OVER_AFTER_MS < serverNow();

/** Everything that someone has booked. */
export function OrdersPage() {
  const mine = useMine(api.listOrders);
  const orders = mine.data;
  useEffect(() => {
    document.title = "Your orders | SeatGate";
  }, []);

  // The next show first, and among those that are over the last one.
  const byStart = orders?.toSorted((a, b) => a.event.starts_at.localeCompare(b.event.starts_at)) ?? [];
  const next = byStart.filter((o) => !isOver(o));
  const over = byStart.filter(isOver).reverse();

  return (
    <MyPage
      mine={mine}
      title="Your orders"
      why="We send you a 6-digit code. Then you see everything booked with this email."
      action="Show my orders"
    >
      {orders && (
        <>
          <h1>Your orders</h1>
          {orders.length === 0 && <p className="lead">Nothing booked with this email yet. <a href="/">See what is on</a></p>}
          <ul className="stubs orders">{next.map((o) => <OrderStub key={o.id} order={o} />)}</ul>
          {over.length > 0 && (
            <>
              <h2 className="over">Already over</h2>
              <ul className="stubs orders">{over.map((o) => <OrderStub key={o.id} order={o} over />)}</ul>
            </>
          )}
          {orders.some((o) => o.event.tmdb_id !== null) && <TmdbCredit />}
        </>
      )}
    </MyPage>
  );
}

const STATUS: Record<Order["status"], string> = {
  pending_capture: "Confirming payment",
  confirmed: "Show tickets",
  capture_failed: "Not paid, not booked",
  canceled: "Cancelled",
};

function OrderStub({ order, over = false }: { order: Order; over?: boolean }) {
  const { event, seats, status } = order;
  const plain = over || status === "capture_failed" || status === "canceled";
  return (
    <li>
      <a className={`ticket stub ${plain ? "paper-plain" : `paper-${event.category}`}`} href={`/orders/${order.id}`}>
        <span className="ticket-main">
          <Artwork of={event} />
          <span>
            <h2>{event.name}</h2>
            <span className="line">{event.venue}, {event.city}</span>
            <span className="line">{dayAndTime(event.starts_at, event.time_zone)}</span>
          </span>
        </span>
        <span className="ticket-end">
          <span className="big">{count(seats.length, "seat")}</span>
          <span className="line">{STATUS[status]}</span>
        </span>
      </a>
    </li>
  );
}
