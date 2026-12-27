import { useEffect, useState } from "react";
import { api, type Event } from "./api";
import { dateTime } from "./format";

export function EventList() {
  const [events, setEvents] = useState<Event[]>();
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    api.listEvents().then(setEvents, () => setFailed(true));
  }, []);

  return (
    <>
      <header className="bar">
        <a className="wordmark" href="/">SeatGate</a>
      </header>
      <main className="events">
        <h1>On sale</h1>
        {failed && <p role="alert">The events could not be loaded. Reload the page to try again.</p>}
        {events?.length === 0 && (
          <p>No events yet. Run <code>make seed</code> to add the demo event.</p>
        )}
        <ul>
          {events?.map((event) => (
            <li key={event.id}>
              <a href={`/events/${event.id}`}>{event.name}</a>
              <span>{event.venue}, {dateTime(event.starts_at)}</span>
            </li>
          ))}
        </ul>
      </main>
    </>
  );
}
