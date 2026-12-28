import { useEffect, useState } from "react";
import { api, ApiError, serverNow, type TitleWithVenues } from "./api";
import { dateTime, facts } from "./format";

/** One title with all its venues and times. Each time has its own seats. */
export function TitlePage({ titleId }: { titleId: string }) {
  const [title, setTitle] = useState<TitleWithVenues>();
  const [failure, setFailure] = useState("");

  useEffect(() => {
    api.getTitle(titleId).then(
      (loaded) => {
        setTitle(loaded);
        document.title = `${loaded.name} | SeatGate`;
      },
      (error) =>
        setFailure(
          error instanceof ApiError && error.status === 404
            ? "There is no such title. The link may be wrong."
            : "The page could not be loaded. Reload it to try again.",
        ),
    );
  }, [titleId]);

  return (
    <>
      <header className="bar">
        <a className="wordmark" href="/">SeatGate</a>
      </header>
      {failure && <p className="load-error" role="alert">{failure}</p>}
      {title && (
        <main className="events">
          <h1>{title.name}</h1>
          <p>{facts(title)}</p>
          <p>{title.description}</p>
          {title.venues.length === 0 && <p>There are no more showtimes.</p>}
          {title.venues.map((venue) => (
            <section key={venue.id} aria-labelledby={venue.id}>
              <h2 id={venue.id}>{venue.name}, {venue.city}</h2>
              <p>{venue.address}</p>
              <ul className="showtimes">
                {venue.showtimes.map((showtime) => (
                  <li key={showtime.event_id}>
                    <a href={`/events/${showtime.event_id}`}>{dateTime(showtime.starts_at)}</a>
                    {Date.parse(showtime.sale_starts_at) > serverNow() && (
                      <span>On sale {dateTime(showtime.sale_starts_at)}</span>
                    )}
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </main>
      )}
    </>
  );
}
