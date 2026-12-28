import type { TitleWithVenues } from "../../api/types";
import { price } from "../../lib/money";
import { categoryName } from "../../lib/shows";
import { duration } from "../../lib/time";
import styles from "./Facts.module.css";

/** What is known about a title. Films from TMDB can lack some of it. */
export function Facts({ title }: { title: TitleWithVenues }) {
  const prices = title.venues.flatMap((v) => v.showtimes.map((s) => s.from_cents));
  return (
    <dl className={styles.facts}>
      <Fact name="Category" value={categoryName(title)} />
      {title.duration_minutes && <Fact name="Length" value={duration(title.duration_minutes)} />}
      {title.languages.length > 0 && <Fact name="Language" value={title.languages.join(", ")} />}
      {title.min_age !== null && <Fact name="Ages" value={title.min_age > 0 ? `${title.min_age} and over` : "Everyone"} />}
      {prices.length > 0 && <Fact name="Tickets" value={`From ${price(Math.min(...prices))}`} />}
    </dl>
  );
}

const Fact = ({ name, value }: { name: string; value: string }) => <div><dt>{name}</dt><dd>{value}</dd></div>;
