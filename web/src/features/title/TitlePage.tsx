import { useCallback, useRef, useState } from "react";
import { ApiError } from "../../api/http";
import { serverNow } from "../../api/serverClock";
import { api } from "../../api/shop";
import type { TitleWithVenues } from "../../api/types";
import { Header } from "../../components/Header";
import { Search } from "../../components/Search";
import { TmdbCredit } from "../../components/TmdbCredit";
import { rememberCity, rememberedCity } from "../../lib/city";
import { paths } from "../../lib/paths";
import { useLoaded } from "../../lib/useLoaded";
import { usePageTitle } from "../../lib/usePageTitle";
import { inColourOf } from "../../pictures/colours";
import { takeOff } from "../../pictures/flight";
import { Picture } from "../../pictures/Picture";
import { Facts } from "./Facts";
import { Showtimes } from "./Showtimes";
import styles from "./TitlePage.module.css";

const whyNot = (error: unknown) =>
  error instanceof ApiError && error.status === 404
    ? "There is no such title. The link may be wrong."
    : "The page could not be loaded. Reload it to try again.";

/** One title with all its venues and times. Each time has its own seats. */
export function TitlePage({ titleId }: { titleId: string }) {
  const { data: title, error } = useLoaded(useCallback(() => api.getTitle(titleId), [titleId]));
  usePageTitle(title?.name);
  return (
    <>
      <Header><Search /></Header>
      <main className="page">
        {error !== undefined && <p role="alert">{whyNot(error)} <a href={paths.home}>See what is on</a></p>}
        {title && <TitleView title={title} />}
      </main>
    </>
  );
}

function TitleView({ title }: { title: TitleWithVenues }) {
  const picture = useRef<HTMLDivElement>(null);
  const [chosenCity, setChosenCity] = useState(rememberedCity);
  const cities = [...new Set(title.venues.map((v) => v.city))];
  const city = cities.includes(chosenCity) ? chosenCity : cities[0];

  function chooseCity(name: string) {
    setChosenCity(name);
    rememberCity(name);
  }

  return (
    <div className={styles.title} {...inColourOf(title)}>
      <div ref={picture} className={styles.wide}>
        <Picture of={title} className={styles.picture} seatSize={14.5} lively />
      </div>
      <div>
        <h1>{title.name}</h1>
        <p className={styles.description}>{title.description}</p>
        <Facts title={title} />
      </div>
      <div>
        {cities.length > 1 && (
          <div className={styles.cities} role="group" aria-label="City">
            {cities.map((name) => (
              <button key={name} type="button" aria-pressed={name === city} onClick={() => chooseCity(name)}>{name}</button>
            ))}
          </div>
        )}
        {city === undefined ? (
          <p>There are no more showtimes. <a href={paths.home}>See what else is on</a></p>
        ) : (
          <Showtimes
            key={city}
            venues={title.venues.filter((v) => v.city === city)}
            now={serverNow()}
            onChoose={(eventId) => takeOff(eventId, picture.current!, title)}
          />
        )}
      </div>
      {title.tmdb_id !== null && <div className={styles.wide}><TmdbCredit filmId={title.tmdb_id} /></div>}
    </div>
  );
}
