import { useEffect, useMemo, useState } from "react";
import { serverNow } from "../../api/serverClock";
import { api } from "../../api/shop";
import type { ListedTitle } from "../../api/types";
import { Header } from "../../components/Header";
import { Search } from "../../components/Search";
import { TmdbCredit } from "../../components/TmdbCredit";
import { rememberCity, rememberedCity } from "../../lib/city";
import { count } from "../../lib/text";
import { isOtherTime } from "../../lib/time";
import { useLoaded } from "../../lib/useLoaded";
import { usePageTitle } from "../../lib/usePageTitle";
import { CityChoice } from "./CityChoice";
import { ComingSoonCard, ShowCard, ShowGrid } from "./ShowCard";
import { FilterBar } from "./FilterBar";
import { Hero } from "./Hero";
import styles from "./HomePage.module.css";
import { busiestCity, citiesOf, find, NO_FILTERS, pickFeatured, readFilters, writeFilters, type Filters } from "./listing";

/** Everything that is on or announced in one city. */
export function HomePage() {
  const { data: titles, error } = useLoaded(api.listTitles);
  const [filters, setFilters] = useState(() => readFilters(location.search));
  const [chosenCity, setChosenCity] = useState(rememberedCity);
  usePageTitle(undefined);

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

  function chooseCity(name: string) {
    setChosenCity(name);
    change({ day: "" }); // something else plays there on other days
  }

  return (
    <>
      <Header>
        <Search value={filters.query} onChange={(query) => change({ query })} />
        {cities.length > 0 && <CityChoice cities={cities} value={city} onChoose={chooseCity} />}
      </Header>
      <main className="page">
        {error !== undefined && <p role="alert">The list could not be loaded. Reload the page to try again.</p>}
        {titles?.length === 0 && (
          <>
            <h1>Nothing is on yet</h1>
            <p className="prose">New shows will be listed here. Please come back later.</p>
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
  // Everything in the city, to know which choices make sense.
  const all = find(titles, city, NO_FILTERS, "on sale", now);
  const found = find(titles, city, filters, "on sale", now);
  const soon = find(titles, city, filters, "coming soon", now);
  const filtered = writeFilters(filters) !== "";
  // It makes room for the results while someone searches, but stays for the
  // other filters. They are below it, and would jump away from the pointer.
  const featured = filters.query ? undefined : pickFeatured(all);
  const listed = filtered ? found : found.filter((f) => f.title !== featured?.title);
  const elsewhere = found.some((f) => f.showtimes.some((s) => isOtherTime(s.starts_at, s.time_zone)));

  return (
    <>
      {featured && <Hero key={featured.title.id} show={featured} />}
      <section aria-labelledby="on-sale">
        <div className={styles.heading}>
          <h1 id="on-sale">On sale in {city}</h1>
          <p className="quiet" role="status">
            {count(found.length, "show")}
            {found.length === 0 && (filtered ? " fit all of these filters." : " on sale here at the moment.")}
            {elsewhere && " Times are local to the venue."}
          </p>
          {filtered && <button type="button" className="link" onClick={() => change(NO_FILTERS)}>Clear filters</button>}
        </div>
        <FilterBar all={all} filters={filters} change={change} />
        <ShowGrid>{listed.map((f) => <ShowCard key={f.title.id} show={f} now={now} />)}</ShowGrid>
      </section>
      {soon.length > 0 && (
        <section className={styles.soon} aria-labelledby="soon">
          <h2 id="soon">Coming soon</h2>
          <p className="quiet prose">These seats aren’t on sale yet, so their pictures are still face down.</p>
          <ShowGrid>{soon.map((f) => <ComingSoonCard key={f.title.id} show={f} />)}</ShowGrid>
        </section>
      )}
      {[...found, ...soon].some((f) => f.title.tmdb_id !== null) && <TmdbCredit />}
    </>
  );
}
