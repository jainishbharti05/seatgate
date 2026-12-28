import type { ReactNode } from "react";
import { inColourOf, type Pictured } from "../pictures/colours";
import { Picture } from "../pictures/Picture";
import styles from "./Pass.module.css";

/** A large ticket: the picture as a strip, below it the text, and next to that whatever proves or explains it. */
export function Pass({ of, label, faceDown = false, aside, children }: {
  of: Pictured & { poster_url: string };
  label?: string;
  /** For a ticket that is no longer good. */
  faceDown?: boolean;
  aside: ReactNode;
  children: ReactNode;
}) {
  return (
    <article className={styles.pass} aria-label={label} {...inColourOf(of)}>
      <div className={styles.strip}><Picture of={of} className={styles.picture} faceDown={faceDown} entrance={!faceDown} /></div>
      <div className={styles.text}>{children}</div>
      <div className={styles.aside}>{aside}</div>
    </article>
  );
}
