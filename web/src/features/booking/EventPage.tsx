import { useMemo } from "react";
import { Bar } from "../../components/Bar";
import { TmdbCredit } from "../../components/TmdbCredit";
import { paths } from "../../lib/paths";
import { dayAndTime } from "../../lib/time";
import { usePageTitle } from "../../lib/usePageTitle";
import { Account } from "../account/Account";
import { BookedTicket } from "./BookedTicket";
import { ChosenSeats } from "./ChosenSeats";
import { HeldSeats } from "./HeldSeats";
import { SeatMap } from "./SeatMap";
import { useBooking } from "./useBooking";

const NO_SEATS: ReadonlySet<number> = new Set();

/** One showtime: its seat map, and next to it everything from choosing seats to the paid ticket. */
export function EventPage({ eventId }: { eventId: string }) {
  const booking = useBooking(eventId);
  const { event, seatMap, loadError, user, selected, hold, notice, busy, toggle, signOut } = booking;
  const mine = useMemo(() => (hold ? new Set(hold.seat_ids) : NO_SEATS), [hold]);

  usePageTitle(event?.name);

  const paid = hold && (hold.status === "booked" || booking.authorized) ? hold : undefined;

  return (
    <>
      <Bar>
        {user && <Account user={user} onSignOut={signOut} />}
      </Bar>
      {loadError && <main className="page"><p role="alert">{loadError} <a href={paths.home}>See what is on</a></p></main>}
      {event && seatMap && paid && (
        <main className={`page paper-${event.category}`}>
          <BookedTicket event={event} hold={paid} sections={seatMap.sections} email={user?.email} onBuyMore={booking.buyMore} />
          <p className="notice" role="status">{notice}</p>
          {event.tmdb_id !== null && <TmdbCredit filmId={event.tmdb_id} />}
        </main>
      )}
      {event && seatMap && !paid && (
        <main className={`page event paper-${event.category}`}>
          <div className="event-title">
            <h1>{event.name}</h1>
            <p>
              {event.venue}, {event.city}, {dayAndTime(event.starts_at, event.time_zone)}.{" "}
              <a href={paths.title(event.title_id)}>Other times</a>
            </p>
          </div>
          <SeatMap
            sections={seatMap.sections}
            selected={selected}
            mine={mine}
            canChoose={!hold && !busy}
            found={booking.found}
            onToggle={toggle}
          />
          <aside className={hold ? "side side-held" : "side"} aria-label="Your seats">
            {hold ? (
              <HeldSeats
                hold={hold}
                event={event}
                email={user?.email}
                checkout={booking.checkout}
                sections={seatMap.sections}
                busy={busy}
                onPay={booking.pay}
                onAuthorized={booking.onAuthorized}
                onRelease={booking.release}
              />
            ) : (
              <ChosenSeats booking={booking} event={event} sections={seatMap.sections} />
            )}
            <p className="notice" role="status">{notice}</p>
          </aside>
        </main>
      )}
      {event && seatMap && !paid && event.tmdb_id !== null && <div className="page"><TmdbCredit filmId={event.tmdb_id} /></div>}
    </>
  );
}
