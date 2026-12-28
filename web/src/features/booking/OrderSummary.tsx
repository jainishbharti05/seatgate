import { serverNow } from "../../api/serverClock";
import type { Event, Section } from "../../api/types";
import { dayAndTime } from "../../lib/time";
import { SeatList } from "./SeatList";

/** Everything that someone should know before they pay. */
export function OrderSummary({ event, seatIds, sections, email }: {
  event: Event;
  seatIds: number[];
  sections: Section[];
  email: string | undefined;
}) {
  return (
    <section aria-label="Your order">
      <div className="summary">
        <div>
          <h3>{event.name}</h3>
          <p>{event.venue}, {event.city}<br />{dayAndTime(event.starts_at, event.time_zone)}</p>
        </div>
        <div>
          <SeatList sections={sections} seatIds={new Set(seatIds)} />
        </div>
      </div>
      <p className="terms">
        No fees come on top. {email && <>The tickets go to <span className="sent-to">{email}</span>. </>}
        {serverNow() < Date.parse(event.cancel_until)
          ? `You can cancel the whole order until ${dayAndTime(event.cancel_until, event.time_zone)} and get your money back.`
          : "It is less than 24 hours to the start, so once paid, the order can’t be cancelled."}
      </p>
    </section>
  );
}
