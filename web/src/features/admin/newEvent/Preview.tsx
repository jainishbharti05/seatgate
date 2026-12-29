import { useMemo } from "react";
import type { Event } from "../../../api/types";
import { money, price } from "../../../lib/money";
import { count } from "../../../lib/text";
import { dayAndTime } from "../../../lib/time";
import { Picture } from "../../../pictures/Picture";
import { Hall } from "../Hall";
import { sizeOf, type Draft } from "./draft";
import styles from "./Preview.module.css";

/** The event as far as it is typed: its picture, and its hall with every seat. */
export function Preview({ draft, show }: { draft: Draft; show: Pick<Event, "artwork" | "category" | "poster_url"> }) {
  const { sections } = draft;
  const hall = useMemo(() => sections.map((section, i) => {
    const { rows, seatsPerRow, cents, seats } = sizeOf(section);
    return {
      key: section.key,
      name: section.name || `Section ${i + 1}`,
      detail: seats > 0 && price(cents / seats),
      rows: seats > 0 ? Array.from({ length: rows }, () => Array<string>(seatsPerRow).fill("--lit")) : [],
    };
  }), [sections]);
  const sizes = sections.map(sizeOf);
  const seats = sizes.reduce((sum, size) => sum + size.seats, 0);
  const cents = sizes.reduce((sum, size) => sum + size.cents, 0);
  const place = [draft.venue, draft.city].filter((text) => text.trim()).join(", ");
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;

  return (
    <div className={`panel ${styles.preview}`}>
      <Picture of={show} className={styles.picture} />
      <div>
        <p className={styles.name}>{draft.name.trim() || "No name yet"}</p>
        {place && <p className="quiet">{place}</p>}
        {draft.startsAt && <p className="quiet">{dayAndTime(new Date(draft.startsAt).toISOString(), zone)}</p>}
      </div>
      <Hall sections={hall} mostHeight={220} />
      <p>{count(seats, "seat")}, {money(cents)} if all are sold</p>
    </div>
  );
}
