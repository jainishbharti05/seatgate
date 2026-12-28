import { memo, useEffect, useEffectEvent, useLayoutEffect, useRef, type CSSProperties } from "react";
import type { Category, Event, Seat, Section } from "../../api/types";
import { money } from "../../lib/money";
import { land } from "../../pictures/flight";
import { wantsCalm } from "../../pictures/seatShape";
import styles from "./SeatMap.module.css";

const FRONT: Record<Category, string> = { movie: "Screen", concert: "Stage", comedy: "Stage", theatre: "Stage", sport: "Court" };

type Props = {
  event: Event;
  sections: Section[];
  /** Chosen but not held yet. */
  selected: ReadonlySet<number>;
  /** Held by this visitor. */
  mine: ReadonlySet<number>;
  /** False while the visitor can't change the choice. */
  canChoose: boolean;
  /** Changes when we have chosen seats for the visitor, who then has to see where they are. */
  found: object | undefined;
  onToggle: (seatId: number) => void;
};

export const SeatMap = memo(function SeatMap({ event, sections, selected, mine, canChoose, found, onToggle }: Props) {
  const hall = useRef<HTMLDivElement>(null);
  const longestRow = Math.max(...sections.flatMap((section) => section.rows.map((row) => row.seats.length)));

  const arrive = useEffectEvent(() => {
    const el = hall.current!;
    // On a narrow screen the hall scrolls sideways. Start in the middle.
    el.scrollLeft = (el.scrollWidth - el.clientWidth) / 2;
    land(event.id, el, [...el.querySelectorAll("button")]);
  });
  useLayoutEffect(() => arrive(), []);

  useEffect(() => {
    if (!found) return;
    const seats = hall.current!.querySelectorAll('[data-look="selected"]');
    seats[Math.floor(seats.length / 2)]?.scrollIntoView({
      block: "nearest",
      inline: "center",
      behavior: wantsCalm() ? "auto" : "smooth",
    });
  }, [found]);

  return (
    <div>
      <div className={styles.hall} ref={hall} data-held={mine.size > 0 || undefined} style={{ "--row": longestRow } as CSSProperties}>
        <div className={styles.plan}>
          <div className={styles.front}>{FRONT[event.category]}</div>
          {sections.map((section) => (
            <section key={section.id} className={styles.section} aria-label={section.name}>
              <h2>{section.name} <span>{money(section.price_cents)}</span></h2>
              {section.rows.map((row) => (
                <div key={row.label} className={styles.row} role="group" aria-label={`Row ${row.label}`}>
                  <span className={styles.label} aria-hidden="true">{row.label}</span>
                  {row.seats.map((seat, n) => (
                    <SeatButton
                      key={seat.id}
                      seat={seat}
                      bend={row.seats.length > 1 ? (2 * n) / (row.seats.length - 1) - 1 : 0}
                      look={mine.has(seat.id) ? "mine" : selected.has(seat.id) ? "selected" : seat.state === "available" ? "available" : "taken"}
                      canChoose={canChoose}
                      onToggle={onToggle}
                    />
                  ))}
                  <span className={styles.label} aria-hidden="true">{row.label}</span>
                </div>
              ))}
            </section>
          ))}
        </div>
      </div>
      <p className={styles.legend}>
        <span><i data-look="available" />Free</span>
        <span><i data-look="selected" />Yours</span>
        <span><i data-look="taken" />Taken</span>
      </p>
    </div>
  );
});

type SeatButtonProps = {
  seat: Seat;
  /** Where the seat is in its row, from -1 at one end to 1 at the other. */
  bend: number;
  look: "available" | "selected" | "mine" | "taken";
  canChoose: boolean;
  onToggle: (seatId: number) => void;
};

// memo skips the seats that didn't change when a new seat map arrives. Without
// it, every refresh would render all 500.
const SeatButton = memo(
  function SeatButton({ seat, bend, look, canChoose, onToggle }: SeatButtonProps) {
    return (
      <button
        type="button"
        className={styles.seat}
        data-look={look}
        style={{ "--bend": bend } as CSSProperties}
        aria-label={`Seat ${seat.number}${look === "taken" ? ", taken" : look === "mine" ? ", held by you" : ""}`}
        aria-pressed={look === "selected" || look === "mine"}
        disabled={!canChoose || look === "taken" || look === "mine"}
        onClick={() => onToggle(seat.id)}
      >
        {seat.number}
      </button>
    );
  },
  (a, b) => a.seat.id === b.seat.id && a.look === b.look && a.canChoose === b.canChoose && a.onToggle === b.onToggle,
);
