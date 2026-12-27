import { useCallback, useEffect, useRef, useState } from "react";
import { api, ApiError, isUnanswered, serverNow, type Event, type Hold, type SeatMap, type User } from "./api";
import { count } from "./format";

// Server-sent events replace this in week 2.
const REFRESH_MS = 2000;

const isOpen = (hold: Hold) => hold.status === "active" || hold.status === "paying";

/** Everything the event page knows and can do. */
export function useBooking(eventId: string) {
  const [event, setEvent] = useState<Event>();
  const [seatMap, setSeatMap] = useState<SeatMap>();
  const [loadError, setLoadError] = useState<string>();
  const [user, setUser] = useState<User>();
  const [selected, setSelected] = useState<ReadonlySet<number>>(new Set());
  const [hold, setHoldState] = useState<Hold>();
  const [notice, setNotice] = useState<string>();
  const [busy, setBusy] = useState(false);

  // The last attempt to hold seats, kept until the server has clearly
  // answered. Trying the same seats again then uses the same key, so an answer
  // that got lost can't turn into "taken" by the visitor's own hold.
  const attempt = useRef<{ key: string; seats: string }>(undefined);

  // The browser remembers the hold, so it survives a reload and shows up in
  // other tabs. The server still decides whether it exists.
  const storageKey = `seatgate-hold-${eventId}`;
  const setHold = useCallback((next: Hold | undefined) => {
    setHoldState(next);
    if (next) localStorage.setItem(storageKey, next.id);
    else localStorage.removeItem(storageKey);
  }, [storageKey]);

  // For refresh, which has to compare with the latest choice.
  const latestSelected = useRef(selected);
  latestSelected.current = selected;

  const refresh = useCallback(async () => {
    const next = await api.getSeats(eventId);
    setSeatMap(next);
    if (attempt.current) return; // the visitor's own request may have taken them
    const free = new Set(
      next.sections.flatMap((s) => s.rows.flatMap((r) => r.seats.filter((x) => x.state === "available").map((x) => x.id))),
    );
    const gone = [...latestSelected.current].filter((id) => !free.has(id));
    if (gone.length === 0) return;
    setSelected((before) => new Set([...before].filter((id) => free.has(id))));
    setNotice(`Someone else just took ${count(gone.length, "seat")} you had chosen.`);
  }, [eventId]);

  const loadHold = useCallback(async (holdId: string) => {
    try {
      const found = await api.getHold(holdId);
      setHold(isOpen(found) ? found : undefined);
      if (isOpen(found)) setSelected(new Set());
      return found;
    } catch (error) {
      if (!isUnanswered(error)) setHold(undefined);
      throw error;
    }
  }, [setHold]);

  useEffect(() => {
    Promise.all([api.getEvent(eventId), refresh()]).then(
      ([loaded]) => setEvent(loaded),
      (error) => setLoadError(
        error instanceof ApiError && error.status === 404
          ? "This event doesn't exist."
          : "The seat map could not be loaded. Reload the page to try again.",
      ),
    );
    api.getSession().then(setUser, () => {}); // not signed in is fine
    const remembered = localStorage.getItem(storageKey);
    if (remembered) loadHold(remembered).catch(() => {});
  }, [eventId, refresh, loadHold, storageKey]);

  useEffect(() => {
    let stopped = false;
    let timer: number;
    const next = () => {
      timer = window.setTimeout(async () => {
        if (!document.hidden) await refresh().catch(() => {}); // the next one may work
        if (!stopped) next();
      }, REFRESH_MS);
    };
    next();
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [refresh]);

  // Another tab held or released seats.
  useEffect(() => {
    const onStorage = (e: StorageEvent) => {
      if (e.key !== storageKey) return;
      if (e.newValue) loadHold(e.newValue).catch(() => {});
      else setHoldState(undefined);
      api.getSession().then(setUser, () => {});
    };
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, [storageKey, loadHold]);

  // When the timer runs out, ask the server instead of assuming.
  useEffect(() => {
    if (!hold) return;
    let timer: number;
    const check = async () => {
      const latest = await api.getHold(hold.id).catch(() => undefined);
      if (!latest || isOpen(latest)) {
        timer = window.setTimeout(check, 1000);
        return;
      }
      setHold(undefined);
      if (latest.status === "expired") setNotice("Your time ran out and the seats were released. You can pick again.");
      refresh().catch(() => {});
    };
    timer = window.setTimeout(check, Math.max(0, Date.parse(hold.expires_at) - serverNow()));
    return () => clearTimeout(timer);
  }, [hold, setHold, refresh]);

  const maxSeats = event?.max_seats_per_hold ?? 0;
  const toggle = useCallback((seatId: number) => {
    setNotice(undefined);
    setSelected((before) => {
      const after = new Set(before);
      if (!after.delete(seatId) && after.size < maxSeats) after.add(seatId);
      return after;
    });
  }, [maxSeats]);

  /** Holds the selected seats, after signing in if an email is given. */
  async function holdSeats(email?: string) {
    setBusy(true);
    setNotice(undefined);
    const seatIds = [...selected].sort((a, b) => a - b);
    try {
      if (email !== undefined) setUser(await api.signIn(email));
      const seats = seatIds.join();
      if (attempt.current?.seats !== seats) attempt.current = { key: crypto.randomUUID(), seats };
      setHold(await api.createHold(eventId, seatIds, attempt.current.key));
      attempt.current = undefined;
      setSelected(new Set());
    } catch (error) {
      if (isUnanswered(error)) {
        setNotice("The server didn't answer. Try again, you won't hold the seats twice.");
        return;
      }
      attempt.current = undefined;
      const { code, details, message } = error as ApiError;
      if (code === "hold_exists" && details.hold_id) {
        await loadHold(details.hold_id).catch(() => {});
        setNotice("You already hold these seats. Release them to pick others.");
      } else if (code === "seats_unavailable") {
        setNotice(`${seatIds.length === 1 ? "This seat was" : `One or more of these ${count(seatIds.length, "seat")} was`} just taken. Pick again.`);
      } else if (code === "unauthenticated") {
        setUser(undefined);
        setNotice("Your sign-in has ended. Enter your email again.");
      } else {
        setNotice(message);
      }
    } finally {
      setBusy(false);
      refresh().catch(() => {});
    }
  }

  async function release() {
    if (!hold) return;
    setBusy(true);
    try {
      await api.releaseHold(hold.id);
      setHold(undefined);
      setNotice("Seats released.");
    } catch {
      setNotice("The seats could not be released. Try again, or let the timer run out.");
    } finally {
      setBusy(false);
      refresh().catch(() => {});
    }
  }

  async function signOut() {
    try {
      await api.signOut();
    } catch (error) {
      if (isUnanswered(error)) {
        setNotice("You could not be signed out. Try again.");
        return;
      }
    }
    setUser(undefined);
    setHold(undefined);
  }

  return { event, seatMap, loadError, user, selected, hold, notice, busy, toggle, holdSeats, release, signOut };
}
