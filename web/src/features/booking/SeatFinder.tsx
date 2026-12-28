import type { Section } from "../../api/types";
import { price } from "../../lib/money";
import { count } from "../../lib/text";
import styles from "./SeatFinder.module.css";
import type { Wish } from "./useSeatChoice";

/** Says how many seats, and gets them side by side. */
export function SeatFinder({ sections, most, busy, wish, onWish, onFind }: {
  sections: Section[];
  most: number;
  busy: boolean;
  wish: Wish;
  onWish: (wish: Wish) => void;
  onFind: (wish: Wish) => void;
}) {
  const seats = Math.min(wish.count, most);
  const change = (by: number) => onWish({ ...wish, count: seats + by });
  return (
    <form
      className={styles.finder}
      onSubmit={(e) => {
        e.preventDefault();
        onFind({ ...wish, count: seats });
      }}
    >
      <div className={styles.stepper} role="group" aria-label="How many side by side">
        <span aria-hidden="true">Or seats side by side</span>
        <button type="button" aria-label="One seat fewer" disabled={seats <= 1} onClick={() => change(-1)}>−</button>
        <b aria-live="polite">{seats}</b>
        <button type="button" aria-label="One seat more" disabled={seats >= most} onClick={() => change(1)}>+</button>
      </div>
      {sections.length > 1 && (
        <select aria-label="Where" value={wish.sectionId ?? ""} onChange={(e) => onWish({ ...wish, sectionId: Number(e.target.value) || undefined })}>
          <option value="">Anywhere</option>
          {sections.map((section) => (
            <option key={section.id} value={section.id}>{section.name}, {price(section.price_cents)}</option>
          ))}
        </select>
      )}
      <button type="submit" className="button button-outline wide" disabled={busy}>{busy ? "Looking…" : `Find ${count(seats, "seat")}`}</button>
    </form>
  );
}
