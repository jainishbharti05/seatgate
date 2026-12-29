import { serverNow } from "../../../api/serverClock";
import { TmdbCredit } from "../../../components/TmdbCredit";
import { paths } from "../../../lib/paths";
import { isOnSale, isOver } from "../../../lib/shows";
import { dayAndTime } from "../../../lib/time";
import { usePageTitle } from "../../../lib/usePageTitle";
import { inColourOf } from "../../../pictures/colours";
import { Picture } from "../../../pictures/Picture";
import type { Event } from "../../../api/types";
import { useEventSeats } from "../../booking/useEventSeats";
import type { Explain } from "../explain";
import styles from "./EventPage.module.css";
import { Sales } from "./Sales";
import { useStats } from "./useStats";
import { WaitingRoom } from "./WaitingRoom";

const nothing = () => {};

/** The sales and the queue of one event, and the rate at which people get in. */
export function EventPage({ eventId, explain }: { eventId: string; explain: Explain }) {
  const { event, seatMap, loadError } = useEventSeats(eventId, nothing);
  const { stats, failure } = useStats(eventId, explain);
  usePageTitle(event ? `${event.name}, admin` : "Admin");
  const problem = loadError ?? failure;

  return (
    <div {...(event && inColourOf(event))}>
      <a className="link" href={paths.admin}>All events</a>
      {event && <Head event={event} />}
      {problem && <p className="error" role="alert">{problem}{stats && failure && " These numbers are old."}</p>}
      {event && stats && (
        <div className={styles.parts}>
          <Sales stats={stats} sections={seatMap?.sections} />
          <WaitingRoom event={event} stats={stats} explain={explain} />
        </div>
      )}
      {event && event.tmdb_id !== null && <TmdbCredit filmId={event.tmdb_id} />}
    </div>
  );
}

function Head({ event }: { event: Event }) {
  const now = serverNow();
  const sale = dayAndTime(event.sale_starts_at, event.time_zone);
  return (
    <div className={styles.head}>
      <Picture of={event} className={styles.picture} entrance />
      <div className={styles.about}>
        <h1>{event.name}</h1>
        <p>{event.venue}, {event.city}, {dayAndTime(event.starts_at, event.time_zone)}</p>
        <p className="quiet">{isOver(event, now) ? "This event is over." : isOnSale(event, now) ? `On sale since ${sale}` : `The sale starts ${sale}`}</p>
      </div>
      <div className={styles.actions}>
        <a className="button" href={paths.gate(event.id)}>Scan tickets at the entrance</a>
        <a className="link" href={paths.event(event.id)}>Seat map</a>
      </div>
    </div>
  );
}
