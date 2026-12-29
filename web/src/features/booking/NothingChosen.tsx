import { useEffect, useState } from "react";
import { serverNow } from "../../api/serverClock";
import type { Event, Section } from "../../api/types";
import { paths } from "../../lib/paths";
import { isOnSale } from "../../lib/shows";
import { count } from "../../lib/text";
import { dayAndTime } from "../../lib/time";
import { SeatFinder } from "./SeatFinder";
import type { Booking } from "./useBooking";

/** Becomes true by itself, for someone who has the page open when the sale starts. */
function useOnSale(event: Event): boolean {
  const [onSale, setOnSale] = useState(() => isOnSale(event, serverNow()));
  useEffect(() => {
    if (onSale) return;
    const timer = setInterval(() => setOnSale(isOnSale(event, serverNow())), 1000);
    return () => clearInterval(timer);
  }, [event, onSale]);
  return onSale;
}

/** What the visitor can do before they have chosen a seat. */
export function NothingChosen({ booking, event, sections }: { booking: Booking; event: Event; sections: Section[] }) {
  const { booked, maxSeats } = booking;
  const onSale = useOnSale(event);
  if (booked > 0 && maxSeats === 0) {
    return (
      <>
        <h2>You have {count(booked, "seat")} for this show</h2>
        <p>That is the most one person can have.</p>
        <a className="button wide" href={paths.orders}>See your tickets</a>
      </>
    );
  }
  if (!onSale) {
    return (
      <>
        <h2>Choose your seats</h2>
        <p>The sale opens {dayAndTime(event.sale_starts_at, event.time_zone)}. Until then you can look around.</p>
      </>
    );
  }
  return (
    <>
      <h2>Choose your seats</h2>
      <p>
        {booked > 0
          ? `You have ${count(booked, "seat")} for this show, so you can pick up to ${maxSeats} more on the map.`
          : `Pick up to ${maxSeats} on the map. The small pale ones are taken.`}
      </p>
      <SeatFinder sections={sections} most={maxSeats} busy={booking.busy} onFind={booking.findSeats} wish={booking.wish} onWish={booking.setWish} />
    </>
  );
}
