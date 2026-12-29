import type { Availability, Event } from "../../../api/types";
import { SeatsLeft } from "../../../components/SeatsLeft";
import { paths } from "../../../lib/paths";
import { availabilityLabel, categoryName, isOnSale } from "../../../lib/shows";
import { clock, dayAndTime } from "../../../lib/time";
import { inColourOf } from "../../../pictures/colours";
import { Picture } from "../../../pictures/Picture";
import type { Show } from "./programme";
import styles from "./ShowRow.module.css";

/** A show on one day. Each of its times is an event of its own, with its own page. */
export function ShowRow({ show: { times }, availability, now }: { show: Show; availability?: Map<string, Availability>; now: number }) {
  const first = times[0]!;
  return (
    <li className={styles.show} {...inColourOf(first)}>
      <Picture of={first} className={styles.picture} />
      <div>
        <h3>{first.name}</h3>
        <p className="quiet">{categoryName(first)}</p>
      </div>
      <ul className={styles.times}>
        {times.map((event) => (
          <li key={event.id}><TimeLink event={event} availability={availability?.get(event.id)} now={now} /></li>
        ))}
      </ul>
    </li>
  );
}

function TimeLink({ event, availability, now }: { event: Event; availability?: Availability; now: number }) {
  const onSale = isOnSale(event, now);
  const label = onSale ? availability && availabilityLabel[availability] : `On sale ${dayAndTime(event.sale_starts_at, event.time_zone)}`;
  return (
    <a className={styles.time} href={paths.adminEvent(event.id)}>
      <span className="visually-hidden">{event.name}, </span>
      <span className={styles.clock}>
        <b>{clock(event.starts_at, event.time_zone)}</b>
        {onSale && availability && <SeatsLeft availability={availability} />}
      </span>
      <span>{event.venue}, {event.city}</span>
      {label && <span className={styles.label}>{label}</span>}
    </a>
  );
}
