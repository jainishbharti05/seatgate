import type { Event, Hold, Section } from "../../api/types";
import { Artwork } from "../../components/Artwork";
import { paths } from "../../lib/paths";
import { count } from "../../lib/text";
import { dayAndTime } from "../../lib/time";
import { SeatList } from "./SeatList";

/** The whole ticket. Its stub is torn off once the seats are paid. */
export function BookedTicket({ event, hold, sections, email, onBuyMore }: {
  event: Event;
  hold: Hold;
  sections: Section[];
  email: string | undefined;
  onBuyMore: () => void;
}) {
  const confirmed = hold.booking?.status === "confirmed";
  return (
    <>
      <h1>{confirmed ? "Booked. See you there!" : "Confirming your booking…"}</h1>
      <div className={confirmed ? "ticket pass torn" : "ticket pass"}>
        <div className="ticket-main">
          <Artwork of={event} />
          <h2>{event.name}</h2>
          <p>{event.venue}, {event.city}<br />{dayAndTime(event.starts_at, event.time_zone)}</p>
          <SeatList sections={sections} seatIds={new Set(hold.seat_ids)} />
        </div>
        <div className="ticket-end">
          {confirmed ? (
            <>
              <p>Booking</p>
              <p className="big">{hold.booking!.id.slice(0, 8)}</p>
              <p>{count(hold.seat_ids.length, "seat")} paid.</p>
              <a className="action" href={paths.order(hold.booking!.id)}>Show your tickets</a>
            </>
          ) : (
            <p>Your card was accepted. This normally takes a few seconds, and sometimes up to a minute.</p>
          )}
        </div>
      </div>
      {confirmed && email && <p className="lead sent">The tickets are also on their way to {email}.</p>}
      {confirmed && (
        <p className="after">
          <button type="button" className="link" onClick={onBuyMore}>Buy more seats</button>
          <a href={paths.home}>See what else is on</a>
        </p>
      )}
    </>
  );
}
