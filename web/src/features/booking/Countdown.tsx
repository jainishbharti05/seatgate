import { useEffect, useState } from "react";
import { serverNow } from "../../api/serverClock";
import { countdown } from "../../lib/time";
import styles from "./Countdown.module.css";

const SEAT_MS = 10_000; // every ten seconds, one seat is gone
const FEWEST_SEATS = 30;
const MOST_SEATS = 60;

/** The time that is left, as a clock and as seats. Give it a new key when the end changes. */
export function Countdown({ until }: { until: string }) {
  const [now, setNow] = useState(serverNow);
  useEffect(() => {
    const timer = setInterval(() => setNow(serverNow()), 250);
    return () => clearInterval(timer);
  }, []);
  const left = Date.parse(until) - now;
  const seatsLeft = Math.ceil(left / SEAT_MS);
  const [seats] = useState(Math.min(MOST_SEATS, Math.max(FEWEST_SEATS, Math.round(left / SEAT_MS))));
  return (
    <div>
      <p className={left < 60_000 ? `${styles.clock} ${styles.low}` : styles.clock} role="timer" aria-label="Time left">
        {countdown(left)}
      </p>
      <div className={styles.seats} aria-hidden="true">
        {Array.from({ length: seats }, (_, n) => <i key={n} className={n < seatsLeft ? undefined : styles.gone} />)}
      </div>
    </div>
  );
}
