import { useEffect, useRef } from "react";
import type { Event, Section } from "../../api/types";
import { count } from "../../lib/text";
import { SignInForm } from "../account/SignInForm";
import styles from "./ChosenSeats.module.css";
import { NothingChosen } from "./NothingChosen";
import { SeatList } from "./SeatList";
import type { Booking } from "./useBooking";

/** The seats that will be held next, and signing in for that. */
export function ChosenSeats({ booking, event, sections }: { booking: Booking; event: Event; sections: Section[] }) {
  const { selected, user, busy, booked, maxSeats, found } = booking;
  const heading = useRef<HTMLHeadingElement>(null);
  // The button that found the seats is gone, so the focus goes to the result.
  useEffect(() => {
    if (found) heading.current!.focus({ preventScroll: true });
  }, [found]);

  if (selected.size === 0) return <NothingChosen booking={booking} event={event} sections={sections} />;

  const holdThem = `Hold ${count(selected.size, "seat")}`;
  return (
    <>
      <h2 ref={heading} tabIndex={-1}>{count(selected.size, "seat")} chosen</h2>
      <SeatList sections={sections} seatIds={selected} />
      <p className={styles.again}>
        {found && <button type="button" className="link" disabled={busy} onClick={() => booking.findSeats(found)}>Find others</button>}
        <button type="button" className="link" disabled={busy} onClick={booking.startAgain}>Start again</button>
      </p>
      {selected.size >= maxSeats && (
        <p>
          {maxSeats < event.max_seats_per_hold ? `With the ${booked} you have, that is the most for one person.` : "That is the most one person can hold."}
        </p>
      )}
      {user ? (
        <button type="button" className="button wide" disabled={busy} onClick={() => booking.holdSeats()}>
          {busy ? "One moment…" : holdThem}
        </button>
      ) : (
        <SignInForm
          why="We send you a 6-digit code. Your seats are held once you enter it."
          action={holdThem}
          busy={busy}
          onSignedIn={booking.holdSeats}
        />
      )}
    </>
  );
}
