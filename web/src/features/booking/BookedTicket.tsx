import type { Event, Hold, Section } from "../../api/types";
import { Pass } from "../../components/Pass";
import { paths } from "../../lib/paths";
import { count } from "../../lib/text";
import { dayAndTime } from "../../lib/time";
import styles from "./BookedTicket.module.css";
import { SeatList } from "./SeatList";

/** What someone sees as soon as they have paid. */
export function BookedTicket({ event, hold, sections, email, onBuyMore }: {
  event: Event;
  hold: Hold;
  sections: Section[];
  email: string | undefined;
  onBuyMore: () => void;
}) {
  const booking = hold.booking?.status === "confirmed" ? hold.booking : undefined;
  return (
    <div className={styles.booked}>
      <h1>{booking ? "Booked. See you there!" : "Confirming your booking…"}</h1>
      <Pass
        of={event}
        aside={
          booking ? (
            <>
              <div>
                <p className="quiet">Booking</p>
                <p className={styles.number}>{booking.id.slice(0, 8)}</p>
              </div>
              <p>{count(hold.seat_ids.length, "seat")} paid.</p>
              <a className="button" href={paths.order(booking.id)}>Show your tickets</a>
            </>
          ) : (
            <p>Your card was accepted. This normally takes a few seconds, and sometimes up to a minute.</p>
          )
        }
      >
        <div>
          <h2>{event.name}</h2>
          <p className="quiet">{event.venue}, {event.city}<br />{dayAndTime(event.starts_at, event.time_zone)}</p>
        </div>
        <SeatList sections={sections} seatIds={new Set(hold.seat_ids)} />
      </Pass>
      {booking && email && <p className="prose">The tickets are also on their way to {email}.</p>}
      {booking && (
        <p className={styles.next}>
          <button type="button" className="link" onClick={onBuyMore}>Buy more seats</button>
          <a className="link" href={paths.home}>See what else is on</a>
        </p>
      )}
    </div>
  );
}
