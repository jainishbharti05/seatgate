import { useMemo } from "react";
import { Header } from "../../components/Header";
import { TmdbCredit } from "../../components/TmdbCredit";
import { paths } from "../../lib/paths";
import { dayAndTime } from "../../lib/time";
import { usePageTitle } from "../../lib/usePageTitle";
import { inColourOf } from "../../pictures/colours";
import { Account } from "../account/Account";
import { BookedTicket } from "./BookedTicket";
import { ChosenSeats } from "./ChosenSeats";
import styles from "./EventPage.module.css";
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
      <Header>
        {user && <Account user={user} onSignOut={signOut} />}
      </Header>
      {loadError && <main className="page"><p role="alert">{loadError} <a href={paths.home}>See what is on</a></p></main>}
      {event && seatMap && (
        <main className="page" {...inColourOf(event)}>
          {paid ? (
            <>
              <BookedTicket event={event} hold={paid} sections={seatMap.sections} email={user?.email} onBuyMore={booking.buyMore} />
              <p className={styles.notice} role="status">{notice}</p>
            </>
          ) : (
            <div className={styles.event}>
              <div className={styles.head}>
                <h1>{event.name}</h1>
                <p className="quiet">
                  {event.venue}, {event.city}, {dayAndTime(event.starts_at, event.time_zone)}.{" "}
                  <a href={paths.title(event.title_id)}>Other times</a>
                </p>
              </div>
              <SeatMap
                event={event}
                sections={seatMap.sections}
                selected={selected}
                mine={mine}
                canChoose={!hold && !busy}
                found={booking.found}
                onToggle={toggle}
              />
              <aside className={hold ? `${styles.side} ${styles.held}` : styles.side} aria-label="Your seats">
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
                <p className={styles.notice} role="status">{notice}</p>
              </aside>
            </div>
          )}
          {event.tmdb_id !== null && <TmdbCredit filmId={event.tmdb_id} />}
        </main>
      )}
    </>
  );
}
