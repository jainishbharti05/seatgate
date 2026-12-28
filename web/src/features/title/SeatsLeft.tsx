import type { Availability } from "../../api/types";
import styles from "./SeatsLeft.module.css";

const SEATS = 8;
const FREE: Record<Availability, number> = { available: SEATS, filling_fast: 4, almost_full: 1, sold_out: 0 };

/** A short row of seats, as full as the hall. The words next to it say the same. */
export function SeatsLeft({ availability }: { availability: Availability }) {
  return (
    <i className={styles.row} aria-hidden="true">
      {Array.from({ length: SEATS }, (_, n) => <i key={n} className={n < FREE[availability] ? styles.free : undefined} />)}
    </i>
  );
}
