import { useState } from "react";
import { serverNow } from "../../../api/serverClock";
import { api } from "../../../api/shop";
import type { Availability, Event } from "../../../api/types";
import { Choices } from "../../../components/Choices";
import { TmdbCredit } from "../../../components/TmdbCredit";
import { paths } from "../../../lib/paths";
import { isOver } from "../../../lib/shows";
import { count } from "../../../lib/text";
import { isOtherTime, longDayOrToday } from "../../../lib/time";
import { useLoaded } from "../../../lib/useLoaded";
import type { Explain } from "../explain";
import { useExplained } from "../useExplained";
import styles from "./EventsPage.module.css";
import { programme, type When } from "./programme";
import { ShowRow } from "./ShowRow";

const WHEN = [["coming", "Coming up"], ["over", "Over"]] as const;

/** How full each showtime is. The list of titles says it already, so nothing else has to count seats. */
const loadAvailability = async () =>
  new Map((await api.listTitles()).flatMap((title) => title.showtimes.map((s) => [s.event_id, s.availability] as const)));

/** All events, with those that come next at the top. */
export function EventsPage({ explain }: { explain: Explain }) {
  const { data: events, failure } = useExplained(api.listEvents, explain);
  // Only an extra. Without it, the list is still complete.
  const { data: availability } = useLoaded(loadAvailability);

  return (
    <>
      <div className={styles.head}>
        <h1>Events</h1>
        <a className="button" href={paths.newEvent}>New event</a>
      </div>
      {failure && <p className="error" role="alert">{failure}</p>}
      {events?.length === 0 && <p className="prose">No events yet. A new one is in the shop as soon as you create it.</p>}
      {events && events.length > 0 && <Programme events={events} availability={availability} />}
    </>
  );
}

function Programme({ events, availability }: { events: Event[]; availability?: Map<string, Availability> }) {
  const [when, setWhen] = useState<When>("coming");
  const [query, setQuery] = useState("");
  const now = serverNow();
  const days = programme(events, when, query, now);
  const found = days.flatMap((day) => day.shows.flatMap((show) => show.times));

  return (
    <>
      <div className={styles.bar}>
        {events.some((e) => isOver(e, now)) && <Choices label="When" choices={WHEN} value={when} onChoose={setWhen} />}
        <label className={styles.search}>
          <span className="visually-hidden">Search events</span>
          <input type="search" className="search" placeholder="Search by show, venue or city" autoComplete="off" value={query} onChange={(e) => setQuery(e.target.value)} />
        </label>
        <p className="quiet" role="status">
          {count(found.length, "event")}
          {found.some((e) => isOtherTime(e.starts_at, e.time_zone)) && ". Times are local to the venue."}
        </p>
      </div>
      {found.length === 0 && (
        <p className="prose">
          {query.trim() ? "No event fits this search. " : "Nothing is coming up. "}
          {query.trim() && <button type="button" className="link" onClick={() => setQuery("")}>Show all events</button>}
        </p>
      )}
      {days.map(({ key, shows }) => {
        const first = shows[0]!.times[0]!;
        return (
          <section key={key} className={styles.day} aria-labelledby={`day-${key}`}>
            <h2 id={`day-${key}`}>{longDayOrToday(first.starts_at, first.time_zone, now)}</h2>
            <ul>
              {shows.map((show) => <ShowRow key={show.titleId} show={show} availability={availability} now={now} />)}
            </ul>
          </section>
        );
      })}
      {found.some((e) => e.tmdb_id !== null) && <TmdbCredit />}
    </>
  );
}
