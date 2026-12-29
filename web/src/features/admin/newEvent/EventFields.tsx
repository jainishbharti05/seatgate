import { useId } from "react";
import type { Category, Event } from "../../../api/types";
import { categories } from "../../../lib/shows";
import { addSection, cityOf, isKnownVenue, MOST_SECTIONS, sameTitle, type Draft, type SectionDraft } from "./draft";
import styles from "./fields.module.css";
import { SectionFields } from "./SectionFields";

type Props = {
  draft: Draft;
  /** What there is already, to suggest names and to ask only for what is new. */
  events: Event[];
  onChange: (part: Partial<Draft>) => void;
};

/** Everything that an event needs, in the order in which someone plans one. */
export function EventFields(props: Props) {
  return (
    <div className={styles.form}>
      <TitleFields {...props} />
      <PlaceFields {...props} />
      <TimeFields {...props} />
      <HallFields {...props} />
    </div>
  );
}

function TitleFields({ draft, events, onChange }: Props) {
  const known = sameTitle(events, draft);
  const names = events.filter((e) => e.category === draft.category).map((e) => e.name);
  return (
    <section className={styles.part} aria-labelledby="show">
      <h2 id="show">The show</h2>
      <div className={styles.fields}>
        <label className="field">
          Category
          <select value={draft.category} onChange={(e) => onChange({ category: e.target.value as Category })}>
            {categories.map(([value, name]) => <option key={value} value={value}>{name}</option>)}
          </select>
        </label>
        <Suggested label="Event name" long values={names} value={draft.name} onChange={(name) => onChange({ name })} />
        {!known && (
          <>
            <label className={`field ${styles.whole}`}>
              Description
              <textarea rows={3} maxLength={2000} value={draft.description} onChange={(e) => onChange({ description: e.target.value })} />
            </label>
            <label className="field">Languages, with commas<input maxLength={200} value={draft.languages} onChange={(e) => onChange({ languages: e.target.value })} /></label>
            <label className="field">Length in minutes<input type="number" min={1} max={1440} value={draft.duration} onChange={(e) => onChange({ duration: e.target.value })} /></label>
            <label className="field">Minimum age<input type="number" min={0} max={21} value={draft.minAge} onChange={(e) => onChange({ minAge: e.target.value })} /></label>
          </>
        )}
      </div>
      <p className="quiet" role="status">
        {known && `This adds a showtime to ${known.name}. Its description and other details stay as they are.`}
      </p>
    </section>
  );
}

function PlaceFields({ draft, events, onChange }: Props) {
  function chooseVenue(venue: string) {
    // Fills in the city, but never replaces one that someone has typed.
    const city = draft.city === "" ? cityOf(events, venue) : undefined;
    onChange(city ? { venue, city } : { venue });
  }
  return (
    <section className={styles.part} aria-labelledby="place">
      <h2 id="place">The place</h2>
      <div className={styles.fields}>
        <Suggested label="Venue" long values={events.map((e) => e.venue)} value={draft.venue} onChange={chooseVenue} />
        <Suggested label="City" values={events.map((e) => e.city)} value={draft.city} onChange={(city) => onChange({ city })} />
        {!isKnownVenue(events, draft) && (
          <label className={`field ${styles.whole}`}>Address of the venue<input maxLength={200} value={draft.address} onChange={(e) => onChange({ address: e.target.value })} /></label>
        )}
      </div>
    </section>
  );
}

function TimeFields({ draft, onChange }: Props) {
  return (
    <section className={styles.part} aria-labelledby="times">
      <h2 id="times">The sale</h2>
      <div className={styles.fields}>
        <label className="field">Sale starts<input type="datetime-local" required value={draft.saleStartsAt} onChange={(e) => onChange({ saleStartsAt: e.target.value })} /></label>
        <label className="field">Event starts<input type="datetime-local" required value={draft.startsAt} onChange={(e) => onChange({ startsAt: e.target.value })} /></label>
        <label className="field">People let in per minute<input type="number" required min={0} max={100_000} value={draft.rate} onChange={(e) => onChange({ rate: e.target.value })} /></label>
      </div>
      <p className="quiet">Times are in your time zone. The waiting room opens 5 minutes before the sale, and you can change the rate at any time.</p>
    </section>
  );
}

function HallFields({ draft: { sections }, onChange }: Props) {
  const change = (key: number, part: Partial<SectionDraft>) =>
    onChange({ sections: sections.map((s) => (s.key === key ? { ...s, ...part } : s)) });
  return (
    <section className={styles.part} aria-labelledby="hall">
      <h2 id="hall">The hall</h2>
      {sections.map((s, i) => (
        <SectionFields
          key={s.key}
          number={i + 1}
          section={s}
          onChange={(part) => change(s.key, part)}
          onRemove={sections.length > 1 ? () => onChange({ sections: sections.filter((other) => other.key !== s.key) }) : undefined}
        />
      ))}
      {sections.length < MOST_SECTIONS && (
        <div><button type="button" className="link" onClick={() => onChange({ sections: addSection(sections) })}>Add a section</button></div>
      )}
    </section>
  );
}

/** A required name that can be new, with those that exist to pick from. */
function Suggested({ label, long = false, values, value, onChange }: {
  label: string;
  /** Takes the room of two fields. */
  long?: boolean;
  values: string[];
  value: string;
  onChange: (value: string) => void;
}) {
  const list = useId();
  return (
    <>
      <label className={long ? `field ${styles.long}` : "field"}>
        {label}
        <input required maxLength={200} autoComplete="off" list={list} value={value} onChange={(e) => onChange(e.target.value)} />
      </label>
      {/* Outside the label, or all the names would be read out as part of it. */}
      <datalist id={list}>{[...new Set(values)].sort().map((name) => <option key={name}>{name}</option>)}</datalist>
    </>
  );
}
