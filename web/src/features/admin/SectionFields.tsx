import styles from "./fields.module.css";

/** A section of the hall as it is typed. The key tells it apart while its name changes. */
export type SectionDraft = { key: number; name: string; price: string; rows: string; seatsPerRow: string };

export function SectionFields({ number, section: s, onChange, onRemove }: {
  number: number;
  section: SectionDraft;
  onChange: (part: Partial<SectionDraft>) => void;
  /** Missing for the only section, because an event needs one. */
  onRemove?: () => void;
}) {
  return (
    <fieldset className="panel">
      <legend>Section {number}</legend>
      <div className={styles.fields}>
        <label className="field">Name<input required maxLength={200} value={s.name} onChange={(e) => onChange({ name: e.target.value })} /></label>
        <label className="field">Price in dollars<input required inputMode="decimal" value={s.price} onChange={(e) => onChange({ price: e.target.value })} /></label>
        <label className="field">Rows<input type="number" required min={1} max={50} value={s.rows} onChange={(e) => onChange({ rows: e.target.value })} /></label>
        <label className="field">Seats per row<input type="number" required min={1} max={50} value={s.seatsPerRow} onChange={(e) => onChange({ seatsPerRow: e.target.value })} /></label>
      </div>
      {onRemove && <button type="button" className="link" onClick={onRemove}>Remove section {number}</button>}
    </fieldset>
  );
}
