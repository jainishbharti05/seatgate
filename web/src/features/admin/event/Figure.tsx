import type { ReactNode } from "react";
import styles from "./Figure.module.css";

/** Numbers next to each other. Their names are above them. */
export const Figures = ({ children }: { children: ReactNode }) => <dl className={styles.figures}>{children}</dl>;

export function Figure({ name, value, colour }: {
  name: string;
  /** Null when nobody knows it at the moment. */
  value: number | string | null;
  /** The CSS variable with the colour of its seats in the hall. */
  colour?: string;
}) {
  return (
    <div role="group" aria-label={name}>
      <dt>{colour && <i style={{ background: `var(${colour})` }} />}{name}</dt>
      <dd>{typeof value === "number" ? value.toLocaleString("en-US") : (value ?? "unknown")}</dd>
    </div>
  );
}
