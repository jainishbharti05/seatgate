import { useCallback, useRef, useState } from "react";

/** What the visitor asked for when they let us find seats. */
export type Wish = { count: number; sectionId?: number };

/**
 * The seats that the visitor has chosen and not held yet. latest has the same
 * seats, for code that runs between two renders.
 */
export function useSeatChoice(initial: () => number[]) {
  const [selected, setSelected] = useState<ReadonlySet<number>>(() => new Set(initial()));
  const latest = useRef(selected);
  // Set while the chosen seats are the ones that we found.
  const [found, setFound] = useState<Wish>();

  /** foundFor says that these seats are our answer to a wish. */
  const choose = useCallback((seatIds: Iterable<number>, foundFor?: Wish) => {
    const seats = new Set(seatIds);
    latest.current = seats;
    setSelected(seats);
    setFound(foundFor);
  }, []);

  return { selected, latest, found, choose };
}
