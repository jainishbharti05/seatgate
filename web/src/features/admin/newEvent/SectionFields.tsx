import { count } from "../../../lib/text";
import { MOST_IN_SECTION, sizeOf, type SectionDraft } from "./draft";
import styles from "./fields.module.css";

export function SectionFields({ number, section: s, onChange, onRemove }: {
  number: number;
  section: SectionDraft;
  onChange: (part: Partial<SectionDraft>) => void;
  /** Missing for the only section, because an event needs one. */
  onRemove?: () => void;
}) {
  return (
    <fieldset className={`panel ${styles.section}`}>
      <legend>Section {number}</legend>
      <div className={styles.sectionFields}>
        <label className="field">Name<input required maxLength={200} value={s.name} onChange={(e) => onChange({ name: e.target.value })} /></label>
        <label className="field">Price in dollars<input required inputMode="decimal" value={s.price} onChange={(e) => onChange({ price: e.target.value })} /></label>
        <label className="field">Rows<input type="number" required min={1} max={MOST_IN_SECTION} value={s.rows} onChange={(e) => onChange({ rows: e.target.value })} /></label>
        <label className="field">Seats per row<input type="number" required min={1} max={MOST_IN_SECTION} value={s.seatsPerRow} onChange={(e) => onChange({ seatsPerRow: e.target.value })} /></label>
      </div>
      <div className={styles.sectionEnd}>
        <span className="quiet">{count(sizeOf(s).seats, "seat")}</span>
        {onRemove && <button type="button" className="link" onClick={onRemove}>Remove section {number}</button>}
      </div>
    </fieldset>
  );
}
