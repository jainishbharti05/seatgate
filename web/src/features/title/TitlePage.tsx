import { useCallback, useState } from "react";
import { ApiError } from "../../api/http";
import { serverNow } from "../../api/serverClock";
import { api } from "../../api/shop";
import type { Showtime, TitleWithVenues, Venue } from "../../api/types";
import { Artwork } from "../../components/Artwork";
import { Bar } from "../../components/Bar";
import { TmdbCredit } from "../../components/TmdbCredit";
import { rememberCity, rememberedCity } from "../../lib/city";
import { price } from "../../lib/money";
import { paths } from "../../lib/paths";
import { availabilityLabel, categoryName, isOnSale } from "../../lib/shows";
import { clock, dayAndTime, dayKey, dayName, duration, isOtherTime } from "../../lib/time";
import { useLoaded } from "../../lib/useLoaded";
import { usePageTitle } from "../../lib/usePageTitle";

const whyNot = (error: unknown) =>
  error instanceof ApiError && error.status === 404
    ? "There is no such title. The link may be wrong."
    : "The page could not be loaded. Reload it to try again.";

/** One title with all its venues and times. Each time has its own seats. */
export function TitlePage({ titleId }: { titleId: string }) {
  const { data: title, error } = useLoaded(useCallback(() => api.getTitle(titleId), [titleId]));
  const [chosenCity, setChosenCity] = useState(rememberedCity);
  usePageTitle(title?.name);

  const cities = [...new Set(title?.venues.map((v) => v.city))];
  const city = cities.includes(chosenCity) ? chosenCity : cities[0];
  const venues = title?.venues.filter((v) => v.city === city) ?? [];

  return (
    <>
      <Bar />
      <main className={`page paper-${title?.category}`}>
        {error !== undefined && <p role="alert">{whyNot(error)} <a href={paths.home}>See what is on</a></p>}
        {title && (
          <>
            <Poster title={title} />
            {cities.length > 1 && (
              <div className="chips" role="group" aria-label="City">
                {cities.map((name) => (
                  <button
                    key={name}
                    type="button"
                    aria-pressed={name === city}
                    onClick={() => {
                      setChosenCity(name);
                      rememberCity(name);
                    }}
                  >
                    {name}
                  </button>
                ))}
              </div>
            )}
            {venues.length === 0 && <p>There are no more showtimes. <a href={paths.home}>See what else is on</a></p>}
            {venues.some((v) => v.showtimes.some((s) => isOtherTime(s.starts_at, v.time_zone))) && (
              <p>Times are local to the venue.</p>
            )}
            {venues.map((venue) => <VenueTimes key={venue.id} venue={venue} />)}
            {title.tmdb_id !== null && <TmdbCredit filmId={title.tmdb_id} />}
          </>
        )}
      </main>
    </>
  );
}

function Poster({ title }: { title: TitleWithVenues }) {
  const prices = title.venues.flatMap((v) => v.showtimes.map((s) => s.from_cents));
  return (
    <div className="ticket poster">
      <div className="ticket-main">
        <Artwork of={title} />
        <h1>{title.name}</h1>
        <p>{title.description}</p>
      </div>
      <dl className="ticket-end facts">
        <Fact name="Category" value={categoryName(title)} />
        {title.duration_minutes && <Fact name="Length" value={duration(title.duration_minutes)} />}
        {title.languages.length > 0 && <Fact name="Language" value={title.languages.join(", ")} />}
        {title.min_age !== null && <Fact name="Ages" value={title.min_age > 0 ? `${title.min_age} and over` : "Everyone"} />}
        {prices.length > 0 && <Fact name="Tickets" value={`From ${price(Math.min(...prices))}`} />}
      </dl>
    </div>
  );
}

const Fact = ({ name, value }: { name: string; value: string }) => <div><dt>{name}</dt><dd>{value}</dd></div>;

/** A link needs no map service of our own, and nobody is tracked before they press it. */
const mapLink = (venue: Venue) =>
  `https://www.google.com/maps/search/?${new URLSearchParams({ api: "1", query: [venue.name, venue.address, venue.city].filter(Boolean).join(", ") })}`;

function VenueTimes({ venue }: { venue: Venue }) {
  const now = serverNow();
  const days = Map.groupBy(venue.showtimes, (s) => dayKey(s.starts_at, venue.time_zone));
  return (
    <section className="venue" aria-labelledby={venue.id}>
      <div>
        <h2 id={venue.id}>{venue.name}, {venue.city}</h2>
        {venue.address && <p>{venue.address}</p>}
        <p><a href={mapLink(venue)} target="_blank" rel="noreferrer">Open the map</a></p>
      </div>
      <div>
        {[...days].map(([key, showtimes]) => (
          <div key={key} className="day">
            <h3>{dayName(showtimes[0]!.starts_at, venue.time_zone, now)}</h3>
            <ul>
              {showtimes.map((s) => <li key={s.event_id}><TimeStub showtime={s} zone={venue.time_zone} now={now} /></li>)}
            </ul>
          </div>
        ))}
      </div>
    </section>
  );
}

function TimeStub({ showtime: s, zone, now }: { showtime: Showtime; zone: string; now: number }) {
  const soldOut = s.availability === "sold_out";
  return (
    <a className={soldOut ? "time time-sold-out" : "time"} href={paths.event(s.event_id)}>
      <span className="big">{clock(s.starts_at, zone)}</span>
      {isOnSale(s, now) ? (
        <>
          {!soldOut && <span>From {price(s.from_cents)}</span>}
          {s.availability !== "available" && <strong>{availabilityLabel[s.availability]}</strong>}
        </>
      ) : (
        <span>On sale {dayAndTime(s.sale_starts_at, zone)}</span>
      )}
    </a>
  );
}
