import { api } from "../../api/shop";
import { serverNow } from "../../api/serverClock";
import type { Order } from "../../api/types";
import { TmdbCredit } from "../../components/TmdbCredit";
import { paths } from "../../lib/paths";
import { count } from "../../lib/text";
import { dayAndTime } from "../../lib/time";
import { usePageTitle } from "../../lib/usePageTitle";
import { inColourOf } from "../../pictures/colours";
import { Picture } from "../../pictures/Picture";
import { MyPage } from "../account/MyPage";
import { useMine } from "../account/useMine";
import styles from "./OrdersPage.module.css";

/** Late people still need their ticket, so a show is over only some hours after its start. */
const OVER_AFTER_MS = 4 * 60 * 60 * 1000;

const isOver = (order: Order) => Date.parse(order.event.starts_at) + OVER_AFTER_MS < serverNow();

/** Everything that someone has booked. */
export function OrdersPage() {
  const mine = useMine(api.listOrders);
  const orders = mine.data;
  usePageTitle("Your tickets");

  // The next show first, and among those that are over the last one.
  const byStart = orders?.toSorted((a, b) => a.event.starts_at.localeCompare(b.event.starts_at)) ?? [];
  const next = byStart.filter((o) => !isOver(o));
  const over = byStart.filter(isOver).reverse();

  return (
    <MyPage
      mine={mine}
      title="Your tickets"
      why="We send you a 6-digit code. Then you see everything booked with this email."
      action="Show my tickets"
    >
      {orders && (
        <>
          <h1>Your tickets</h1>
          {orders.length === 0 && <p className="prose">Nothing booked with this email yet. <a href={paths.home}>See what is on</a></p>}
          <ul className={styles.orders}>{next.map((o) => <OrderRow key={o.id} order={o} />)}</ul>
          {over.length > 0 && (
            <>
              <h2 className={styles.over}>Already over</h2>
              <ul className={styles.orders}>{over.map((o) => <OrderRow key={o.id} order={o} over />)}</ul>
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

function OrderRow({ order, over = false }: { order: Order; over?: boolean }) {
  const { event, seats, status } = order;
  const Name = over ? "h3" : "h2"; // the list of what is over has a heading of its own
  const useless = over || status === "capture_failed" || status === "canceled";
  return (
    <li {...inColourOf(event)}>
      <a href={paths.order(order.id)}>
        <Picture of={event} className={styles.picture} faceDown={useless} />
        <span>
          <Name>{event.name}</Name>
          <span className={styles.line}>{event.venue}, {event.city}</span>
          <span className={styles.line}>{dayAndTime(event.starts_at, event.time_zone)}</span>
        </span>
        <span className={styles.state}>
          <span className={styles.line}>{count(seats.length, "seat")}</span>
          <span className={useless ? undefined : styles.open}>{STATUS[status]}</span>
        </span>
      </a>
    </li>
  );
}
