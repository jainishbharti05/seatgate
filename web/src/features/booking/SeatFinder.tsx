import type { Section } from "../../api/types";
import { price } from "../../lib/money";
import { count } from "../../lib/text";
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
  return (
    <form
      className="finder"
      onSubmit={(e) => {
        e.preventDefault();
        onFind({ ...wish, count: seats });
      }}
    >
      <fieldset>
        <legend>Or let us find seats side by side</legend>
        <div className="how-many">
          {Array.from({ length: most }, (_, i) => i + 1).map((n) => (
            <label key={n} className={n <= seats ? "punched" : undefined}>
              <input type="radio" name="count" aria-label={count(n, "seat")} checked={n === seats} onChange={() => onWish({ ...wish, count: n })} />
              <span>{n}</span>
            </label>
          ))}
        </div>
      </fieldset>
      <div className="finder-end">
        {sections.length > 1 && (
          <select aria-label="Where" value={wish.sectionId ?? ""} onChange={(e) => onWish({ ...wish, sectionId: Number(e.target.value) || undefined })}>
            <option value="">Anywhere</option>
            {sections.map((section) => (
              <option key={section.id} value={section.id}>{section.name}, {price(section.price_cents)}</option>
            ))}
          </select>
        )}
        <button type="submit" className="action" disabled={busy}>{busy ? "Looking…" : `Find ${count(seats, "seat")}`}</button>
      </div>
    </form>
  );
}
