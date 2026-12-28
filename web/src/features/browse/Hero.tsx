import { useRef } from "react";
import { paths } from "../../lib/paths";
import { day } from "../../lib/time";
import { inColourOf } from "../../pictures/colours";
import { Picture } from "../../pictures/Picture";
import styles from "./Hero.module.css";
import type { Found } from "./listing";

/** The show at the top of the page. Its text takes the place of some seats in the picture. */
export function Hero({ show: { title, showtimes } }: { show: Found }) {
  const text = useRef<HTMLDivElement>(null);
  const first = showtimes[0]!;
  const last = showtimes.at(-1)!;
  const from = day(first.starts_at, first.time_zone);
  const to = day(last.starts_at, last.time_zone);
  return (
    <a className={title.poster_url ? `${styles.hero} ${styles.withPoster}` : styles.hero} href={paths.title(title.id)} {...inColourOf(title)}>
      <Picture of={title} className={styles.picture} seatSize={14.5} align={0.78} hole={text} entrance lively />
      <div ref={text} className={styles.text}>
        <h2>{title.name}</h2>
        <p className="quiet">{first.venue}, {from}{to !== from && ` to ${to}`}</p>
        <span className="button">See times</span>
      </div>
    </a>
  );
}
