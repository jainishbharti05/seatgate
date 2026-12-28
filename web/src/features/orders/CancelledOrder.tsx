import type { Order } from "../../api/types";
import { Artwork } from "../../components/Artwork";
import { money } from "../../lib/money";
import { count, seatNumbers } from "../../lib/text";

/** What is left of the order: which seats they were, and where the money is. */
export function CancelledOrder({ order }: { order: Order }) {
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
