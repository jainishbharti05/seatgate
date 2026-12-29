import { useRef, useState, type FormEvent } from "react";
import { adminApi } from "../../../api/admin";
import { serverNow } from "../../../api/serverClock";
import { api } from "../../../api/shop";
import type { Event } from "../../../api/types";
import { paths } from "../../../lib/paths";
import { useLoaded } from "../../../lib/useLoaded";
import { usePageTitle } from "../../../lib/usePageTitle";
import { inColourOf } from "../../../pictures/colours";
import type { Explain } from "../explain";
import { newDraft, readDraft, sameTitle, type Draft } from "./draft";
import { EventFields } from "./EventFields";
import styles from "./NewEventPage.module.css";
import { Preview } from "./Preview";

const NO_EVENTS: Event[] = [];

/** Creates a showtime with its seats, and its title and venue if they are new. */
export function NewEventPage({ explain }: { explain: Explain }) {
  const [draft, setDraft] = useState(() => newDraft(serverNow()));
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  // Only for suggestions, so the form works without an answer.
  const { data: events = NO_EVENTS } = useLoaded(api.listEvents);
  // The id stays the same until something in the form changes. If an answer gets
  // lost and the admin presses the button again, there is still one event.
  const last = useRef({ content: "", id: "" });
  usePageTitle("New event");

  const change = (part: Partial<Draft>) => setDraft((before) => ({ ...before, ...part }));
  const show = sameTitle(events, draft) ?? { artwork: "", category: draft.category, poster_url: "" };

  async function submit(e: FormEvent) {
    e.preventDefault();
    const event = readDraft(draft);
    if (typeof event === "string") return setFailure(event);
    const content = JSON.stringify(event);
    if (last.current.content !== content) last.current = { content, id: crypto.randomUUID() };

    setBusy(true);
    setFailure("");
    try {
      const { id } = await adminApi.createEvent({ id: last.current.id, ...event });
      location.assign(paths.adminEvent(id));
    } catch (error) {
      setFailure(explain(error));
      setBusy(false);
    }
  }

  return (
    <div {...inColourOf(show)}>
      <a className="link" href={paths.admin}>All events</a>
      <h1 className={styles.title}>New event</h1>
      <form className={styles.columns} onSubmit={submit}>
        <EventFields draft={draft} events={events} onChange={change} />
        <aside className={styles.side} aria-label="Preview">
          <Preview draft={draft} show={show} />
          {failure && <p className="error" role="alert">{failure}</p>}
          <button type="submit" className={`button wide ${styles.create}`} disabled={busy}>Create event</button>
        </aside>
      </form>
    </div>
  );
}
