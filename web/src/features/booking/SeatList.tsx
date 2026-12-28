import type { Section } from "../../api/types";
import { money } from "../../lib/money";
import { seatNumbers } from "../../lib/text";
import styles from "./SeatList.module.css";

/** One line for all seats in a row, and the total. */
export function SeatList({ sections, seatIds }: { sections: Section[]; seatIds: ReadonlySet<number> }) {
  const rows = sections.flatMap((section) =>
    section.rows.flatMap((row) => {
      const numbers = row.seats.filter((seat) => seatIds.has(seat.id)).map((seat) => seat.number);
      return numbers.length > 0 ? [{ section, label: row.label, numbers }] : [];
    }),
  );
  const total = rows.reduce((sum, { section, numbers }) => sum + numbers.length * section.price_cents, 0);
  return (
    <dl className={styles.list}>
      {rows.map(({ section, label, numbers }) => (
        <div key={`${section.id} ${label}`}>
          <dt>
            Row {label}, {seatNumbers(numbers)}
            <span>{section.name}, {numbers.length > 1 && `${numbers.length} × `}{money(section.price_cents)}</span>
          </dt>
          <dd>{money(numbers.length * section.price_cents)}</dd>
        </div>
      ))}
      <div className={styles.total}>
        <dt>Total</dt>
        <dd>{money(total)}</dd>
      </div>
    </dl>
  );
}
