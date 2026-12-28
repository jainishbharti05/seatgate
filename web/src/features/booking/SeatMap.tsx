import { memo, useEffect, useLayoutEffect, useRef, type CSSProperties } from "react";
import type { Seat, Section } from "../../api/types";
import { money } from "../../lib/money";

type Props = {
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

export const SeatMap = memo(function SeatMap({ sections, selected, mine, canChoose, found, onToggle }: Props) {
  // On a narrow screen the hall scrolls sideways. Start in the middle.
  const hall = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = hall.current!;
    el.scrollLeft = (el.scrollWidth - el.clientWidth) / 2;
  }, []);
  useEffect(() => {
    if (!found) return;
    const seats = hall.current!.querySelectorAll(".seat-selected");
    seats[Math.floor(seats.length / 2)]?.scrollIntoView({
      block: "nearest",
      inline: "center",
      behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth",
    });
  }, [found]);

  return (
    <div className="hall" ref={hall}>
      <div className="hall-plan">
        <div className="stage">Stage</div>
        {sections.map((section) => (
          <section key={section.id} className="tier" aria-label={section.name}>
            <h2>
              {section.name} <span>{money(section.price_cents)}</span>
            </h2>
            {section.rows.map((row) => (
              <div key={row.label} className="row" role="group" aria-label={`Row ${row.label}`}>
                <span className="row-label" aria-hidden="true">{row.label}</span>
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
                <span className="row-label" aria-hidden="true">{row.label}</span>
              </div>
            ))}
          </section>
        ))}
      </div>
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
        className={`seat seat-${look}`}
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
