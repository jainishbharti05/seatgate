import type { Order } from "../../api/types";
import { Pass } from "../../components/Pass";
import { money } from "../../lib/money";
import { count, seatNumbers } from "../../lib/text";
import styles from "./CancelledOrder.module.css";

/** What is left of the order: which seats they were, and where the money is. */
export function CancelledOrder({ order }: { order: Order }) {
  const rows = Map.groupBy(order.seats, (seat) => `${seat.section}, row ${seat.row}`);
  return (
    <Pass
      of={order.event}
      label="Cancelled order"
      faceDown
      aside={
        <div role="status">
          {order.refund === undefined ? (
            <p>Nothing was paid, so there is no refund.</p>
          ) : (
            <>
              <p className="quiet">{order.refund === "done" ? "Refunded" : "Refund on its way"}</p>
              <p className={styles.amount}>{money(order.total_cents)}</p>
              <p>It can take 5 to 10 business days to show on your card.</p>
            </>
          )}
        </div>
      }
    >
      <h2>{count(order.seats.length, "seat")} given back</h2>
      <div>{[...rows].map(([row, seats]) => <p key={row}>{row}, {seatNumbers(seats.map((s) => s.number))}</p>)}</div>
    </Pass>
  );
}
