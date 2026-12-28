import { serverNow } from "../api/serverClock";
import { dayKey, dayParts } from "../lib/time";
import styles from "./DayTiles.module.css";

/** Any moment of a day, and where. */
export type Day = { starts_at: string; time_zone: string };

/** Days to choose from, of which one is chosen. The value is the day's dayKey. */
export function DayTiles({ days, value, any = false, onChoose }: {
  days: Day[];
  value: string;
  /** Also offers all days together, which is an empty value. */
  any?: boolean;
  onChoose: (day: string) => void;
}) {
  const now = serverNow();
  return (
    <div className={styles.days} role="group" aria-label="Day">
      {any && <button type="button" aria-pressed={value === ""} onClick={() => onChoose("")}>Any<b>day</b></button>}
      {days.map(({ starts_at, time_zone }) => {
        const key = dayKey(starts_at, time_zone);
        const { name, number, month } = dayParts(starts_at, time_zone, now);
        return (
          <button key={key} type="button" aria-pressed={key === value} aria-label={`${name} ${number} ${month}`} onClick={() => onChoose(key)}>
            {name}<b>{number}</b>
          </button>
        );
      })}
    </div>
  );
}
