import { useEffect, useRef, useState, type FormEvent } from "react";
import { api, type Category, type Event, type NewEvent } from "./api";
import { categories, count, dayAndTime, parseMoney } from "./format";

type Explain = (error: unknown) => string;

export function AdminEvents({ explain }: { explain: Explain }) {
  const [events, setEvents] = useState<Event[]>();
  const [failure, setFailure] = useState("");

  useEffect(() => {
    api.listEvents().then(setEvents, (error) => setFailure(explain(error)));
  }, [explain]);

  return (
    <>
      <h1>Events</h1>
      {failure && <p role="alert">{failure}</p>}
      {events?.length === 0 && <p>No events yet.</p>}
      <ul className="admin-events">
        {events?.map((event) => (
          <li key={event.id}>
            <a href={`/admin/events/${event.id}`}>{event.name}</a>
            <span>{event.venue}, {event.city}, {dayAndTime(event.starts_at, event.time_zone)}</span>
          </li>
        ))}
      </ul>
      <EventForm explain={explain} />
    </>
  );
}

type SectionDraft = { key: number; name: string; price: string; rows: string; seatsPerRow: string };

const emptySection = (key: number): SectionDraft => ({ key, name: "", price: "50.00", rows: "10", seatsPerRow: "20" });

const DAY_MS = 24 * 60 * 60 * 1000;

/** The value of a datetime-local field, which is in the time zone of the browser. */
function localTime(ms: number): string {
  const offset = new Date(ms).getTimezoneOffset() * 60_000;
  return new Date(ms - offset).toISOString().slice(0, 16);
}

function EventForm({ explain }: { explain: Explain }) {
  const [sections, setSections] = useState([{ ...emptySection(0), name: "Floor" }]);
  const [times] = useState(() => ({ sale: localTime(Date.now()), start: localTime(Date.now() + 30 * DAY_MS) }));
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const nextKey = useRef(1);
  // The id stays the same until something in the form changes. If an answer gets
  // lost and the admin presses the button again, there is still one event.
  const last = useRef({ content: "", id: "" });

  const seats = sections.reduce((sum, s) => sum + Number(s.rows) * Number(s.seatsPerRow), 0);

  const change = (key: number, part: Partial<SectionDraft>) =>
    setSections((all) => all.map((s) => (s.key === key ? { ...s, ...part } : s)));

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    const text = (name: string) => String(form.get(name));
    const parsed: NewEvent["sections"] = [];
    for (const s of sections) {
      const cents = parseMoney(s.price);
      if (cents === undefined) {
        setFailure(`${s.price} is not a price. Write it like 45.00.`);
        return;
      }
      parsed.push({ name: s.name, price_cents: cents, rows: Number(s.rows), seats_per_row: Number(s.seatsPerRow) });
    }
    const event = {
      name: text("name"),
      category: text("category") as Category,
      description: text("description"),
      languages: text("languages").split(",").map((name) => name.trim()).filter(Boolean),
      duration_minutes: Number(text("duration")) || null,
      min_age: Number(text("min_age")),
      venue: text("venue"),
      city: text("city"),
      address: text("address"),
      time_zone: Intl.DateTimeFormat().resolvedOptions().timeZone,
      starts_at: new Date(text("starts_at")).toISOString(),
      sale_starts_at: new Date(text("sale_starts_at")).toISOString(),
      admit_per_minute: Number(text("rate")),
      sections: parsed,
    };
    const content = JSON.stringify(event);
    if (last.current.content !== content) last.current = { content, id: crypto.randomUUID() };

    setBusy(true);
    setFailure("");
    try {
      const { id } = await api.createEvent({ id: last.current.id, ...event });
      location.assign(`/admin/events/${id}`);
    } catch (error) {
      setFailure(explain(error));
      setBusy(false);
    }
  }

  return (
    <form className="admin-form" onSubmit={submit}>
      <h2>New event</h2>
      <div className="fields">
        <label className="field">Event name<input name="name" required maxLength={200} /></label>
        <label className="field">
          Category
          <select name="category" defaultValue="concert">
            {categories.map(([value, name]) => <option key={value} value={value}>{name}</option>)}
          </select>
        </label>
        <label className="field">Venue<input name="venue" required maxLength={200} /></label>
        <label className="field">City<input name="city" required maxLength={200} /></label>
        <label className="field">Event starts<input name="starts_at" type="datetime-local" required defaultValue={times.start} /></label>
        <label className="field">Sale starts<input name="sale_starts_at" type="datetime-local" required defaultValue={times.sale} /></label>
        <label className="field">People let in per minute<input name="rate" type="number" required min={0} max={100_000} defaultValue={100} /></label>
      </div>
      <p>Times are in your time zone. The waiting room opens 5 minutes before the sale.</p>

      <fieldset>
        <legend>Details for the event page</legend>
        <p>
          Only for a title or venue that is new. Use the same name and category again to add another
          showtime of a title, and its details stay as they are.
        </p>
        <label className="field">Description<textarea name="description" rows={3} maxLength={2000} /></label>
        <div className="fields">
          <label className="field">Languages, with commas<input name="languages" maxLength={200} /></label>
          <label className="field">Length in minutes<input name="duration" type="number" min={1} max={1440} /></label>
          <label className="field">Minimum age<input name="min_age" type="number" min={0} max={21} defaultValue={0} /></label>
          <label className="field">Address of the venue<input name="address" maxLength={200} /></label>
        </div>
      </fieldset>

      {sections.map((s, i) => (
        <fieldset key={s.key}>
          <legend>Section {i + 1}</legend>
          <div className="fields">
            <label className="field">Name<input required maxLength={200} value={s.name} onChange={(e) => change(s.key, { name: e.target.value })} /></label>
            <label className="field">Price in dollars<input required inputMode="decimal" value={s.price} onChange={(e) => change(s.key, { price: e.target.value })} /></label>
            <label className="field">Rows<input type="number" required min={1} max={50} value={s.rows} onChange={(e) => change(s.key, { rows: e.target.value })} /></label>
            <label className="field">Seats per row<input type="number" required min={1} max={50} value={s.seatsPerRow} onChange={(e) => change(s.key, { seatsPerRow: e.target.value })} /></label>
          </div>
          {sections.length > 1 && (
            <button type="button" className="link" onClick={() => setSections((all) => all.filter((other) => other !== s))}>
              Remove section {i + 1}
            </button>
          )}
        </fieldset>
      ))}
      {sections.length < 20 && (
        <button type="button" className="link" onClick={() => setSections((all) => [...all, emptySection(nextKey.current++)])}>
          Add a section
        </button>
      )}
      <p>{count(seats, "seat")}</p>
      <button type="submit" className="action" disabled={busy}>Create event</button>
      {failure && <p className="card-error" role="alert">{failure}</p>}
    </form>
  );
}
