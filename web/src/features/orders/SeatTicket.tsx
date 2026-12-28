import type { Order, OrderedSeat } from "../../api/types";
import { Pass } from "../../components/Pass";
import { dayAndTime } from "../../lib/time";
import { QrCode } from "./QrCode";
import styles from "./SeatTicket.module.css";

/** The ticket of one seat. All of it is on each, because people send screenshots of single ones. */
export function SeatTicket({ order: { event }, seat, position }: {
  order: Order;
  seat: OrderedSeat;
  /** Like "Ticket 1 of 3". */
  position: string;
}) {
  const { code, qr } = seat.ticket!;
  const place = `Row ${seat.row}, seat ${seat.number}`;
  return (
    <Pass
      of={event}
      label={`Ticket for ${seat.section}, ${place}`}
      aside={
        <div className={styles.code}>
          <QrCode rows={qr} label={`QR code for ${place}`} />
          <p>{code.match(/.{4}/g)!.join(" ")}</p>
        </div>
      }
    >
      <div>
        <h2>{event.name}</h2>
        <p className="quiet">{event.venue}, {event.city}<br />{dayAndTime(event.starts_at, event.time_zone)}</p>
      </div>
      <dl className={styles.seat}>
        <div><dt>Section</dt><dd>{seat.section}</dd></div>
        <div><dt>Row</dt><dd>{seat.row}</dd></div>
        <div><dt>Seat</dt><dd>{seat.number}</dd></div>
      </dl>
      <p className="quiet">{position}</p>
    </Pass>
  );
}
