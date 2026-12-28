import type { ReactNode } from "react";
import { price } from "../../lib/money";
import { paths } from "../../lib/paths";
import { availabilityLabel } from "../../lib/shows";
import { count } from "../../lib/text";
import { dayAndTime, dayOrToday } from "../../lib/time";
import { inColourOf } from "../../pictures/colours";
import { Picture } from "../../pictures/Picture";
import type { Found } from "./listing";
import styles from "./ShowCard.module.css";

export const ShowGrid = ({ children }: { children: ReactNode }) => <ul className={styles.grid}>{children}</ul>;

/** A show that is on sale, with the next time that can still be booked. */
export function ShowCard({ show: { title, showtimes }, now }: { show: Found; now: number }) {
  const next = showtimes.find((s) => s.availability !== "sold_out") ?? showtimes[0]!;
  const venues = new Set(showtimes.map((s) => s.venue)).size;
  const from = Math.min(...showtimes.map((s) => s.from_cents));
  const label = availabilityLabel[next.availability];
  return (
    <li {...inColourOf(title)}>
      <a className={styles.card} href={paths.title(title.id)}>
        <Picture of={title} className={styles.picture} />
        <h2>{title.name}</h2>
        <p>{next.venue}{venues > 1 && ` and ${count(venues - 1, "other venue")}`}</p>
        <p>
          {dayOrToday(next.starts_at, next.time_zone, now)}
          {showtimes.length > 1 && `, ${showtimes.length} showtimes`}
          {next.availability !== "sold_out" && `, from ${price(from)}`}
        </p>
        {label && <p><strong>{label}</strong></p>}
      </a>
    </li>
  );
}

/** One whose sale hasn't started. Its seats are face down until someone points at them. */
export function ComingSoonCard({ show: { title, showtimes } }: { show: Found }) {
  const { venue, time_zone: zone, sale_starts_at } = showtimes[0]!;
  return (
    <li {...inColourOf(title)}>
      <a className={styles.card} href={paths.title(title.id)}>
        <Picture of={title} className={styles.picture} faceDown />
        <h3>{title.name}</h3>
        <p>{venue}</p>
        <p>On sale {dayAndTime(sale_starts_at, zone)}</p>
      </a>
    </li>
  );
}
