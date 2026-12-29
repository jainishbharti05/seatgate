import { useEffect, useRef, type ReactNode } from "react";
import { paintRows } from "../../pictures/hall";
import { onThemeChange } from "../../theme/theme";
import styles from "./Hall.module.css";

const LARGEST_SEAT = 24; // in CSS pixels, with the gap next to it
const SMALLEST_SEAT = 5;

export type HallSection = {
  key: number;
  name: string;
  /** What to say about it next to its name. */
  detail: ReactNode;
  /** The CSS variable with the colour of each seat. */
  rows: string[][];
};

/** A hall from above, the first section nearest to the stage. All seats have the same size. */
export function Hall({ sections, mostHeight }: {
  sections: HallSection[];
  /** Of all seats together, in CSS pixels, unless they would get too small. */
  mostHeight: number;
}) {
  const longest = Math.max(1, ...sections.flatMap((s) => s.rows.map((row) => row.length)));
  const rows = sections.reduce((sum, s) => sum + s.rows.length, 0);
  const seat = Math.max(SMALLEST_SEAT, Math.min(LARGEST_SEAT, mostHeight / Math.max(1, rows)));
  return (
    <ul className={styles.hall} style={{ maxWidth: Math.max(longest * seat, 280) }}>
      {sections.map((s) => (
        <li key={s.key}>
          <p className={styles.caption}><b>{s.name}</b><span>{s.detail}</span></p>
          {s.rows.length > 0 && <Seats rows={s.rows} longest={longest} seat={seat} />}
        </li>
      ))}
    </ul>
  );
}

function Seats({ rows, longest, seat }: { rows: string[][]; longest: number; seat: number }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  useEffect(() => {
    const paint = () => paintRows(canvas.current!, rows);
    const resized = new ResizeObserver(paint); // calls back at once, too
    resized.observe(canvas.current!);
    const stopTheme = onThemeChange(paint);
    return () => {
      resized.disconnect();
      stopTheme();
    };
  }, [rows]);
  const width = Math.max(...rows.map((row) => row.length));
  return (
    <canvas
      ref={canvas}
      className={styles.seats}
      style={{ width: `${(100 * width) / longest}%`, maxWidth: width * seat, aspectRatio: `${width} / ${rows.length}` }}
      aria-hidden="true"
    />
  );
}
