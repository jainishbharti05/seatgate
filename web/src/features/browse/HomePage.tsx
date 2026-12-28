import { useEffect, useMemo, useState } from "react";
import { serverNow } from "../../api/serverClock";
import { api } from "../../api/shop";
import type { Category, ListedTitle } from "../../api/types";
import { Artwork } from "../../components/Artwork";
import { Bar } from "../../components/Bar";
import { TmdbCredit } from "../../components/TmdbCredit";
import { rememberCity, rememberedCity } from "../../lib/city";
import { price } from "../../lib/money";
import { paths } from "../../lib/paths";
import { availabilityLabel, categoryName } from "../../lib/shows";
import { count } from "../../lib/text";
import { clock, day, dayKey, dayName, isOtherTime } from "../../lib/time";
import { useLoaded } from "../../lib/useLoaded";
import { busiestCity, citiesOf, daysOf, find, languagesOf, MAX_PRICES, NO_FILTERS, readFilters, writeFilters, type Filters, type Found } from "./listing";

const DAYS_SHOWN = 7;

const KINDS: [Category | "", string][] = [
  ["", "Everything"], ["movie", "Movies"], ["concert", "Concerts"], ["comedy", "Comedy"], ["theatre", "Theatre"], ["sport", "Sports"],
];

export function HomePage() {
  const { data: titles, error } = useLoaded(api.listTitles);
  const [filters, setFilters] = useState(() => readFilters(location.search));
  const [chosenCity, setChosenCity] = useState(rememberedCity);

  // Without a new entry in the history, "back" leaves the page and doesn't walk
  // through every filter.
  useEffect(() => {
    history.replaceState(null, "", location.pathname + writeFilters(filters));
  }, [filters]);

  const cities = useMemo(() => citiesOf(titles ?? []), [titles]);
  const city = cities.includes(chosenCity) ? chosenCity : busiestCity(titles ?? []);
  // Also a city that nobody chose, so that the next page shows the same one.
  useEffect(() => {
    if (city) rememberCity(city);
  }, [city]);
  const change = (part: Partial<Filters>) => setFilters((before) => ({ ...before, ...part }));

  return (
    <>
      <Bar>
        {cities.length > 0 && (
          <label className="inline-select city">
            City
            <select
              value={city}
              onChange={(e) => {
                setChosenCity(e.target.value);
                change({ day: "" }); // something else plays there on other days
              }}
            >
              {cities.map((name) => <option key={name}>{name}</option>)}
            </select>
          </label>
        )}
      </Bar>
      <main className="page">
        {error !== undefined && <p role="alert">The list could not be loaded. Reload the page to try again.</p>}
        {titles?.length === 0 && (
          <>
            <h1>Nothing is on yet</h1>
            <p>New shows will be listed here. Please come back later.</p>
          </>
        )}
        {titles && titles.length > 0 && <Listing titles={titles} city={city} filters={filters} change={change} />}
      </main>
    </>
  );
}

function Listing({ titles, city, filters, change }: {
  titles: ListedTitle[];
  city: string;
  filters: Filters;
  change: (part: Partial<Filters>) => void;
}) {
  const now = serverNow();
  // Everything on this side of the switch, to know which choices make sense.
  const all = find(titles, city, { ...NO_FILTERS, soon: filters.soon }, now);
  const found = find(titles, city, filters, now);
  const days = daysOf(all, DAYS_SHOWN);
  const languages = languagesOf(all);
  const filtered = writeFilters({ ...filters, soon: false }) !== "";
  const elsewhere = found.some((f) => f.showtimes.some((s) => isOtherTime(s.starts_at, s.time_zone)));

  return (
    <>
      <h1>{filters.soon ? `Coming soon to ${city}` : `On sale in ${city}`}</h1>
      <div className="filters">
        <Chips
          label="Sale"
          options={[["", "On sale"], ["soon", "Coming soon"]]}
          value={filters.soon ? "soon" : ""}
          onChoose={(value) => change({ soon: value === "soon", day: "" })}
        />
        <Chips
          label="Category"
          options={KINDS}
          value={filters.category}
          onChoose={(value) => change({ category: value as Category | "" })}
        />
        {!filters.soon && (
          <Chips
            label="Day"
            options={[["", "Any day"], ...days.map((s): [string, string] => [dayKey(s.starts_at, s.time_zone), dayName(s.starts_at, s.time_zone, now)])]}
            value={filters.day}
            onChoose={(value) => change({ day: value })}
          />
        )}
        <div className="narrow">
          <label className="search">
            <span className="hidden">Search by name or venue</span>
            <input
              type="search"
              placeholder="Search by name or venue"
              value={filters.query}
              onChange={(e) => change({ query: e.target.value })}
            />
          </label>
          <label className="inline-select">
            Language
            <select value={filters.language} onChange={(e) => change({ language: e.target.value })}>
              <option value="">Any</option>
              {/* One from an old link stays visible, or nobody would know why the list is empty. */}
              {[...new Set([...languages, filters.language])].filter(Boolean).map((name) => <option key={name}>{name}</option>)}
            </select>
          </label>
          <label className="inline-select">
            Price
            <select value={filters.maxPrice} onChange={(e) => change({ maxPrice: Number(e.target.value) })}>
              <option value={0}>Any</option>
              {MAX_PRICES.map((cents) => <option key={cents} value={cents}>Up to {price(cents)}</option>)}
            </select>
          </label>
        </div>
      </div>

      <p className="found" role="status">
        {count(found.length, "show")}
        {found.length === 0 && (filtered ? " fit all of these filters." : filters.soon ? " announced here at the moment." : " on sale here at the moment.")}
        {elsewhere && " Times are local to the venue."}
      </p>
      {filtered && (
        <button type="button" className="link" onClick={() => change({ ...NO_FILTERS, soon: filters.soon })}>Clear filters</button>
      )}
      <ul className="stubs">
        {found.map((f) => <Stub key={f.title.id} found={f} soon={filters.soon} now={now} />)}
      </ul>
      {found.some((f) => f.title.tmdb_id !== null) && <TmdbCredit />}
    </>
  );
}

/** A row of choices of which exactly one is active. */
function Chips({ label, options, value, onChoose }: {
  label: string;
  options: [value: string, name: string][];
  value: string;
  onChoose: (value: string) => void;
}) {
  return (
    <div className="chips" role="group" aria-label={label}>
      {options.map(([key, name]) => (
        <button key={key} type="button" aria-pressed={key === value} onClick={() => onChoose(key)}>{name}</button>
      ))}
    </div>
  );
}

/** One title as a ticket. Its end shows the next time that can still be booked. */
function Stub({ found: { title, showtimes }, soon, now }: { found: Found; soon: boolean; now: number }) {
  const next = showtimes.find((s) => s.availability !== "sold_out") ?? showtimes[0]!;
  const venues = new Set(showtimes.map((s) => s.venue)).size;
  const from = Math.min(...showtimes.map((s) => s.from_cents));
  const label = availabilityLabel[next.availability];
  return (
    <li>
      <a className={`ticket stub paper-${title.category}`} href={paths.title(title.id)}>
        <span className="ticket-main">
          <Artwork of={title} />
          <span>
            <h2>{title.name}</h2>
            <span className="line">
              {categoryName(title)} at {next.venue}{venues > 1 && ` and ${count(venues - 1, "other venue")}`}
            </span>
            {title.languages.length > 0 && <span className="line">{title.languages.join(", ")}</span>}
            {showtimes.length > 1 && <span className="line">{showtimes.length} showtimes</span>}
          </span>
        </span>
        {soon ? (
          <span className="ticket-end">
            <span className="line">On sale</span>
            <span className="big">{dayName(next.sale_starts_at, next.time_zone, now)}</span>
            <span className="line">{clock(next.sale_starts_at, next.time_zone)}</span>
            <span className="line">Plays {day(next.starts_at, next.time_zone)}</span>
          </span>
        ) : (
          <span className="ticket-end">
            <span className="big">{clock(next.starts_at, next.time_zone)}</span>
            <span className="line">{dayName(next.starts_at, next.time_zone, now)}</span>
            {next.availability !== "sold_out" && <span className="line">From {price(from)}</span>}
            {label && <strong>{label}</strong>}
          </span>
        )}
      </a>
    </li>
  );
}
