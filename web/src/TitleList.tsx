import { useEffect, useState } from "react";
import { api, type Title } from "./api";
import { facts } from "./format";

export function TitleList() {
  const [titles, setTitles] = useState<Title[]>();
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    api.listTitles().then(setTitles, () => setFailed(true));
  }, []);

  return (
    <>
      <header className="bar">
        <a className="wordmark" href="/">SeatGate</a>
      </header>
      <main className="events">
        <h1>What’s on</h1>
        {failed && <p role="alert">The list could not be loaded. Reload the page to try again.</p>}
        {titles?.length === 0 && (
          <p>Nothing yet. Run <code>make seed</code> to add the sample data.</p>
        )}
        <ul>
          {titles?.map((title) => (
            <li key={title.id}>
              <a href={`/titles/${title.id}`}>{title.name}</a>
              <span>{facts(title)}</span>
            </li>
          ))}
        </ul>
      </main>
    </>
  );
}
