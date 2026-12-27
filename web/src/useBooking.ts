import { useCallback, useEffect, useRef, useState } from "react";
import { forgetAdmission, getAdmission, type Place } from "./admission";
import { api, ApiError, isUnanswered, serverNow, type Checkout, type Event, type Hold, type SeatMap, type User } from "./api";
import { count } from "./format";

// Server-sent events replace this in week 2.
const REFRESH_MS = 2000;
const PAYMENT_POLL_MS = 1000;

/** The seats are the visitor's, at least for now. */
const isMine = (hold: Hold) => hold.status === "active" || hold.status === "paying" || hold.status === "booked";

const isConfirmed = (hold: Hold) => hold.booking?.status === "confirmed";

/** Why a hold that was shown as the visitor's is gone. */
function reasonItEnded(before: Hold, after: Hold): string | undefined {
  if (after.booking?.status === "capture_failed") {
    return "The payment could not be completed, so the seats were released. You have not been charged.";
  }
  if (after.status !== "expired") return undefined; // released in another tab
  return before.status === "paying"
    ? "Your time ran out before the payment was done, and the seats were released. You have not been charged."
    : "Your time ran out and the seats were released. You can pick again.";
}

/** Everything the event page knows and can do. */
export function useBooking(eventId: string) {
  const [event, setEvent] = useState<Event>();
  const [seatMap, setSeatMap] = useState<SeatMap>();
  const [loadError, setLoadError] = useState<string>();
  const [user, setUser] = useState<User>();
  const [selected, setSelected] = useState<ReadonlySet<number>>(new Set());
  const [hold, setHoldState] = useState<Hold>();
  const [checkout, setCheckout] = useState<Checkout>();
  // The card was accepted, but the server may not have heard about it yet.
  const [authorized, setAuthorized] = useState(false);
  const [notice, setNotice] = useState<string>();
  const [busy, setBusy] = useState(false);
  // Set while the visitor is in the waiting room, and this ends the wait.
  const [place, setPlace] = useState<Place>();
  const waiting = useRef<AbortController>(undefined);
  useEffect(() => () => waiting.current?.abort(), []);

  // The last attempt to hold seats, kept until the server has clearly
  // answered. Trying the same seats again then uses the same key, so an answer
  // that got lost can't turn into "taken" by the visitor's own hold.
  const attempt = useRef<{ key: string; seats: string }>(undefined);

  // The browser remembers the hold, so it survives a reload and shows up in
  // other tabs. The server still decides whether it exists.
  const storageKey = `seatgate-hold-${eventId}`;
  const setHold = useCallback((next: Hold | undefined) => {
    setHoldState(next);
    if (!next) {
      setCheckout(undefined);
      setAuthorized(false);
    }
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
      setHold(isMine(found) ? found : undefined);
      if (isMine(found)) setSelected(new Set());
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
      else setHold(undefined);
      api.getSession().then(setUser, () => {});
    };
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, [storageKey, loadHold, setHold]);

  // Only the server knows when a hold ends or becomes a booking. While someone
  // pays, ask often. Before that, ask when the timer runs out.
  useEffect(() => {
    if (!hold || isConfirmed(hold)) return;
    let stopped = false;
    let timer: number;
    const check = async () => {
      const latest = await api.getHold(hold.id).catch(() => undefined);
      if (stopped) return;
      if (latest && !isMine(latest)) {
        setHold(undefined);
        setNotice(reasonItEnded(hold, latest));
        refresh().catch(() => {});
      } else if (latest && (latest.status !== hold.status || latest.booking?.status !== hold.booking?.status)) {
        setHold(latest); // which starts this effect again
      } else {
        timer = window.setTimeout(check, PAYMENT_POLL_MS);
      }
    };
    const wait = hold.status === "active" ? Date.parse(hold.expires_at) - serverNow() : PAYMENT_POLL_MS;
    timer = window.setTimeout(check, Math.max(0, wait));
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [hold, setHold, refresh]);

  /** Starts paying, or gets the same payment again. */
  const startCheckout = useCallback(async (current: Hold) => {
    setBusy(true);
    setNotice(undefined);
    try {
      const started = await api.checkout(current.id, crypto.randomUUID());
      setHold({ ...current, status: "paying", expires_at: started.expires_at });
      setCheckout(started);
    } catch (error) {
      if (isUnanswered(error)) {
        setNotice("The payment could not be started. Your seats are still held, so please try again.");
      } else if ((error as ApiError).code === "already_booked") {
        await loadHold(current.id).catch(() => {});
      } else {
        setNotice((error as ApiError).message);
        if ((error as ApiError).code === "hold_ended") setHold(undefined);
      }
    } finally {
      setBusy(false);
    }
  }, [setHold, loadHold]);

  // After a reload, or in another tab, the card form needs its secret again.
  const payingId = hold?.status === "paying" ? hold.id : undefined;
  const latestHold = useRef(hold);
  latestHold.current = hold;
  const hasCheckout = checkout !== undefined;
  useEffect(() => {
    if (payingId && !hasCheckout) void startCheckout(latestHold.current!);
  }, [payingId, hasCheckout, startCheckout]);

  const maxSeats = event?.max_seats_per_hold ?? 0;
  const toggle = useCallback((seatId: number) => {
    setNotice(undefined);
    setSelected((before) => {
      const after = new Set(before);
      if (!after.delete(seatId) && after.size < maxSeats) after.add(seatId);
      return after;
    });
  }, [maxSeats]);

  /** Waits in the waiting room if necessary, and returns the admission. */
  async function admission(): Promise<string> {
    const controller = new AbortController();
    waiting.current = controller;
    try {
      return await getAdmission(eventId, setPlace, controller.signal);
    } finally {
      waiting.current = undefined;
      setPlace(undefined);
    }
  }

  async function leaveQueue() {
    waiting.current?.abort();
    // If this fails, the server drops the place once nobody asks for it.
    await api.leaveQueue(eventId).catch(() => {});
  }

  /** Holds the selected seats, after signing in if an email is given. */
  async function holdSeats(email?: string) {
    setBusy(true);
    setNotice(undefined);
    let seatIds: number[] = [];
    try {
      if (email !== undefined) setUser(await api.signIn(email));
      for (let firstTry = true; ; firstTry = false) {
        const token = await admission();
        // Read now, because others can take seats while the visitor waits.
        seatIds = [...latestSelected.current].sort((a, b) => a - b);
        if (seatIds.length === 0) {
          setNotice("It's your turn. The seats you had chosen are gone, so pick others.");
          return;
        }
        const seats = seatIds.join();
        if (attempt.current?.seats !== seats) attempt.current = { key: crypto.randomUUID(), seats };
        try {
          setHold(await api.createHold(eventId, seatIds, attempt.current.key, token));
          break;
        } catch (error) {
          const refused = error instanceof ApiError && error.code.startsWith("admission_");
          if (refused) forgetAdmission(eventId);
          if (!refused || !firstTry) throw error;
          attempt.current = undefined;
        }
      }
      attempt.current = undefined;
      setSelected(new Set());
    } catch (error) {
      if (error instanceof DOMException && error.name === "AbortError") return; // left the queue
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
    } catch (error) {
      if (error instanceof ApiError && error.code === "already_booked") {
        await loadHold(hold.id).catch(() => {});
        setNotice("Your payment had already gone through, so the seats are yours.");
        return;
      }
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
    forgetAdmission(eventId); // it is for this user only
    setUser(undefined);
    setHold(undefined);
  }

  return {
    event, seatMap, loadError, user, selected, hold, checkout, authorized, notice, busy, place,
    toggle, holdSeats, leaveQueue, release, signOut,
    pay: () => hold && startCheckout(hold),
    onAuthorized: useCallback(() => setAuthorized(true), []),
    buyMore: () => setHold(undefined),
  };
}
