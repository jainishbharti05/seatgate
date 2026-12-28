import { useEffect, useEffectEvent, useRef, useState } from "react";
import { ApiError } from "../../api/http";
import { api } from "../../api/shop";
import type { Event, Seat, SeatMap, SeatStates } from "../../api/types";
import { watchSeats } from "./liveSeats";

/** Returns the map with these states. Rows without a change stay the same object. */
function withStates(map: SeatMap, changes: SeatStates): SeatMap {
  const states = new Map(changes);
  const changed = (seat: Seat) => (states.get(seat.id) ?? seat.state) !== seat.state;
  return {
    ...map,
    sections: map.sections.map((section) => ({
      ...section,
      rows: section.rows.map((row) =>
        row.seats.some(changed)
          ? { ...row, seats: row.seats.map((seat) => (changed(seat) ? { ...seat, state: states.get(seat.id)! } : seat)) }
          : row,
      ),
    })),
  };
}

/**
 * Loads an event with its seat map, and keeps the map up to date. Calls onMap
 * after every change. latestMap is for code that runs between two renders.
 */
export function useEventSeats(eventId: string, onMap: () => void) {
  const [event, setEvent] = useState<Event>();
  const [seatMap, setSeatMap] = useState<SeatMap>();
  const [loadError, setLoadError] = useState<string>();
  const latestMap = useRef<SeatMap>(undefined);

  const show = useEffectEvent((map: SeatMap) => {
    latestMap.current = map;
    setSeatMap(map);
    onMap();
  });

  useEffect(() => {
    Promise.all([api.getEvent(eventId), api.getSeats(eventId)]).then(
      ([loaded, map]) => {
        setEvent(loaded);
        show(map);
      },
      (error) => setLoadError(
        error instanceof ApiError && error.status === 404
          ? "This event doesn't exist."
          : "The seat map could not be loaded. Reload the page to try again.",
      ),
    );
  }, [eventId]);

  const mapLoaded = seatMap !== undefined;
  useEffect(() => {
    if (!mapLoaded) return;
    return watchSeats(eventId, (changes) => show(withStates(latestMap.current!, changes)));
  }, [mapLoaded, eventId]);

  return { event, seatMap, loadError, latestMap };
}
