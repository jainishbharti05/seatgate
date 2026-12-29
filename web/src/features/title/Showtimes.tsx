import { useState } from "react";
import type { Showtime, Venue } from "../../api/types";
import { DayTiles } from "../../components/DayTiles";
import { price } from "../../lib/money";
import { paths } from "../../lib/paths";
import { availabilityLabel, isOnSale } from "../../lib/shows";
import { clock, dayAndTime, dayKey, isOtherTime } from "../../lib/time";
import { SeatsLeft } from "../../components/SeatsLeft";
import styles from "./Showtimes.module.css";

/** A link needs no map service of our own, and nobody is tracked before they press it. */
const mapLink = (venue: Venue) =>
  `https://www.google.com/maps/search/?${new URLSearchParams({ api: "1", query: [venue.name, venue.address, venue.city].filter(Boolean).join(", ") })}`;

/** The days of a title in one city, and the times on the chosen one. */
export function Showtimes({ venues, now, onChoose }: { venues: Venue[]; now: number; onChoose: (eventId: string) => void }) {
  const all = venues
    .flatMap((venue) => venue.showtimes.map((s) => ({ ...s, time_zone: venue.time_zone, day: dayKey(s.starts_at, venue.time_zone) })))
    .toSorted((a, b) => a.starts_at.localeCompare(b.starts_at));
  const days = [...Map.groupBy(all, (s) => s.day).values()].map((showtimes) => showtimes[0]!);
  // Starts with the first day that someone can still book.
  const [day, setDay] = useState(() => (all.find((s) => s.availability !== "sold_out") ?? all[0])?.day ?? "");

  return (
    <>
      <DayTiles days={days} value={day} onChoose={setDay} />
      {all.some((s) => isOtherTime(s.starts_at, s.time_zone)) && <p className={styles.local}>Times are local to the venue.</p>}
      {venues.map((venue) => {
        const showtimes = venue.showtimes.filter((s) => dayKey(s.starts_at, venue.time_zone) === day);
        if (showtimes.length === 0) return null;
        return (
          <section key={venue.id} className={styles.venue} aria-labelledby={venue.id}>
            <h2 id={venue.id}>{venue.name}, {venue.city}</h2>
            <p className="quiet">
              {venue.address && `${venue.address}. `}
              <a href={mapLink(venue)} target="_blank" rel="noreferrer">Open the map</a>
            </p>
            <ul>
              {showtimes.map((s) => (
                <li key={s.event_id}>
                  <TimeLink showtime={s} zone={venue.time_zone} now={now} onChoose={() => onChoose(s.event_id)} />
                </li>
              ))}
            </ul>
          </section>
        );
      })}
    </>
  );
}

function TimeLink({ showtime: s, zone, now, onChoose }: { showtime: Showtime; zone: string; now: number; onChoose: () => void }) {
  const soldOut = s.availability === "sold_out";
  return (
    <a className={soldOut ? `${styles.time} ${styles.soldOut}` : styles.time} href={paths.event(s.event_id)} onClick={onChoose}>
      <b>{clock(s.starts_at, zone)}</b>
      {isOnSale(s, now) ? (
        <>
          <SeatsLeft availability={s.availability} />
          <span>{[!soldOut && `From ${price(s.from_cents)}`, availabilityLabel[s.availability]].filter(Boolean).join(", ")}</span>
        </>
      ) : (
        <span>On sale {dayAndTime(s.sale_starts_at, zone)}</span>
      )}
    </a>
  );
}
