import type { Order, OrderedSeat } from "../../api/types";
import { Artwork } from "../../components/Artwork";
import { dayAndTime } from "../../lib/time";
import { QrCode } from "./QrCode";

/** The stub that is torn off at the entrance has the QR code. */
export function SeatTicket({ order: { event }, seat }: { order: Order; seat: OrderedSeat }) {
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
