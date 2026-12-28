import type { Category } from "../../api/types";
import { DayTiles } from "../../components/DayTiles";
import { price } from "../../lib/money";
import styles from "./FilterBar.module.css";
import { daysOf, languagesOf, MAX_PRICES, type Filters, type Found } from "./listing";

const DAYS_SHOWN = 7;

const KINDS: [Category | "", string][] = [
  ["", "Everything"], ["movie", "Movies"], ["concert", "Concerts"], ["comedy", "Comedy"], ["theatre", "Theatre"], ["sport", "Sports"],
];

/** Narrows the list. `all` is what there would be without any filter. */
export function FilterBar({ all, filters, change }: { all: Found[]; filters: Filters; change: (part: Partial<Filters>) => void }) {
  // One from an old link stays visible, or nobody would know why the list is empty.
  const languages = [...new Set([...languagesOf(all), filters.language])].filter(Boolean);
  return (
    <div className={styles.bar}>
      <div className={styles.kinds} role="group" aria-label="Category">
        {KINDS.map(([value, name]) => (
          <button key={value} type="button" aria-pressed={value === filters.category} onClick={() => change({ category: value })}>{name}</button>
        ))}
      </div>
      <div>
        <label>
          <span className="visually-hidden">Language</span>
          <select className={styles.select} value={filters.language} onChange={(e) => change({ language: e.target.value })}>
            <option value="">Any language</option>
            {languages.map((name) => <option key={name}>{name}</option>)}
          </select>
        </label>{" "}
        <label>
          <span className="visually-hidden">Price</span>
          <select className={styles.select} value={filters.maxPrice} onChange={(e) => change({ maxPrice: Number(e.target.value) })}>
            <option value={0}>Any price</option>
            {MAX_PRICES.map((cents) => <option key={cents} value={cents}>Up to {price(cents)}</option>)}
          </select>
        </label>
      </div>
      <DayTiles any days={daysOf(all, DAYS_SHOWN)} value={filters.day} onChoose={(day) => change({ day })} />
    </div>
  );
}
