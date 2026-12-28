import { api } from "../../api/shop";
import { paths } from "../../lib/paths";
import { dayAndTime } from "../../lib/time";
import styles from "./AdminEventsPage.module.css";
import { EventForm } from "./EventForm";
import type { Explain } from "./explain";
import { useExplained } from "./useExplained";

/** All events that are still to come, and a form for a new one. */
export function AdminEventsPage({ explain }: { explain: Explain }) {
  const { data: events, failure } = useExplained(api.listEvents, explain);

  return (
    <>
      <h1>Events</h1>
      {failure && <p role="alert">{failure}</p>}
      {events?.length === 0 && <p>No events yet.</p>}
      <ul className={styles.events}>
        {events?.map((event) => (
          <li key={event.id}>
            <a href={paths.adminEvent(event.id)}>{event.name}</a>
            <span className="quiet">{event.venue}, {event.city}, {dayAndTime(event.starts_at, event.time_zone)}</span>
          </li>
        ))}
      </ul>
      <EventForm explain={explain} />
    </>
  );
}
