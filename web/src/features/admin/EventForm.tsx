import { useRef, useState, type FormEvent } from "react";
import { adminApi } from "../../api/admin";
import type { Category, NewEvent } from "../../api/types";
import { parseMoney } from "../../lib/money";
import { paths } from "../../lib/paths";
import { categories } from "../../lib/shows";
import { count } from "../../lib/text";
import type { Explain } from "./explain";
import styles from "./EventForm.module.css";
import fieldStyles from "./fields.module.css";
import { SectionFields, type SectionDraft } from "./SectionFields";

const emptySection = (key: number): SectionDraft => ({ key, name: "", price: "50.00", rows: "10", seatsPerRow: "20" });

const DAY_MS = 24 * 60 * 60 * 1000;

/** The value of a datetime-local field, which is in the time zone of the browser. */
function localTime(ms: number): string {
  const offset = new Date(ms).getTimezoneOffset() * 60_000;
  return new Date(ms - offset).toISOString().slice(0, 16);
}

/** Turns what was typed into an event. A string says what is wrong with it. */
function readEvent(form: FormData, sections: SectionDraft[]): Omit<NewEvent, "id"> | string {
  const text = (name: string) => String(form.get(name));
  const parsed: NewEvent["sections"] = [];
  for (const s of sections) {
    const cents = parseMoney(s.price);
    if (cents === undefined) return `${s.price} is not a price. Write it like 45.00.`;
    parsed.push({ name: s.name, price_cents: cents, rows: Number(s.rows), seats_per_row: Number(s.seatsPerRow) });
  }
  return {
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
}

/** Creates a showtime with its seats, and its title and venue if they are new. */
export function EventForm({ explain }: { explain: Explain }) {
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
    const event = readEvent(new FormData(e.currentTarget), sections);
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
    <form className={styles.form} onSubmit={submit}>
      <h2>New event</h2>
      <div className={fieldStyles.fields}>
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

      <fieldset className="panel">
        <legend>Details for the event page</legend>
        <p>
          Only for a title or venue that is new. Use the same name and category again to add another
          showtime of a title, and its details stay as they are.
        </p>
        <label className="field">Description<textarea name="description" rows={3} maxLength={2000} /></label>
        <div className={fieldStyles.fields}>
          <label className="field">Languages, with commas<input name="languages" maxLength={200} /></label>
          <label className="field">Length in minutes<input name="duration" type="number" min={1} max={1440} /></label>
          <label className="field">Minimum age<input name="min_age" type="number" min={0} max={21} defaultValue={0} /></label>
          <label className="field">Address of the venue<input name="address" maxLength={200} /></label>
        </div>
      </fieldset>

      {sections.map((s, i) => (
        <SectionFields
          key={s.key}
          number={i + 1}
          section={s}
          onChange={(part) => change(s.key, part)}
          onRemove={sections.length > 1 ? () => setSections((all) => all.filter((other) => other.key !== s.key)) : undefined}
        />
      ))}
      {sections.length < 20 && (
        <button type="button" className="link" onClick={() => setSections((all) => [...all, emptySection(nextKey.current++)])}>
          Add a section
        </button>
      )}
      <p>{count(seats, "seat")}</p>
      <button type="submit" className="button" disabled={busy}>Create event</button>
      {failure && <p className="error" role="alert">{failure}</p>}
    </form>
  );
}
