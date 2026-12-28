import { useCallback, useEffect, useEffectEvent, useRef, useState } from "react";
import { enter, forgetAdmission } from "./admission";
import { api, ApiError, isTooMany, isUnanswered, type Order, type User } from "./api";
import { forgetErrand, readErrand, saveErrand, waitingPath } from "./errand";
import { count } from "./format";
import { useEventSeats } from "./useEventSeats";
import { HOLD_KEY_PREFIX, useHold } from "./useHold";

/** Someone's seats for an event. The server counts the same way, and has the last word. */
const countBooked = (orders: Order[], eventId: string) =>
  orders
    .filter((order) => order.event.id === eventId && (order.status === "confirmed" || order.status === "pending_capture"))
    .reduce((sum, order) => sum + order.seats.length, 0);

/** What the visitor asked for when they let us find seats. */
export type Wish = { count: number; sectionId?: number };

const NOTHING: ReadonlySet<number> = new Set();

/**
 * Everything the event page knows and can do: who the visitor is, which seats
 * they choose, and how those become a hold. useEventSeats has the map, and
 * useHold what happens from the hold to the booking.
 */
export function useBooking(eventId: string) {
  const [user, setUser] = useState<User>();
  // Someone who comes from the waiting page has already chosen seats.
  const [selected, setSelected] = useState<ReadonlySet<number>>(() => new Set(readErrand(eventId)?.seatIds));
  // The same seats, for code that runs between two renders. Only select changes them.
  const latestSelected = useRef(selected);
  const select = useCallback((seats: ReadonlySet<number>) => {
    latestSelected.current = seats;
    setSelected(seats);
  }, []);
  const [notice, setNotice] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [booked, setBooked] = useState(0);
  const [wish, setWish] = useState<Wish>({ count: 2 });
  // Set while the chosen seats are the ones that we found.
  const [found, setFound] = useState<Wish>();

  // The last attempt to hold seats, kept until the server has clearly
  // answered. Trying the same seats again then uses the same key, so an answer
  // that got lost can't turn into "taken" by the visitor's own hold.
  const attempt = useRef<{ key: string; seats: string }>(undefined);

  const { event, seatMap, loadError, latestMap } = useEventSeats(eventId, dropTakenSeats);
  const { hold, setHold, loadHold, ...payment } = useHold(eventId, { setBusy, setNotice, onFound: () => select(NOTHING) });

  /** Takes seats out of the choice that others got first. */
  function dropTakenSeats() {
    if (!latestMap.current || attempt.current) return; // the visitor's own request may have taken them
    const free = new Set(
      latestMap.current.sections.flatMap((s) => s.rows.flatMap((r) => r.seats.filter((x) => x.state === "available").map((x) => x.id))),
    );
    const left = [...latestSelected.current].filter((id) => free.has(id));
    const gone = latestSelected.current.size - left.length;
    if (gone === 0) return;
    select(new Set(left));
    setNotice(`Someone else just took ${count(gone, "seat")} you had chosen.`);
  }

  // Again when another tab holds or releases seats, because it can have signed in or out.
  useEffect(() => {
    const loadUser = () => void api.getSession().then(setUser, () => {}); // not signed in is fine
    loadUser();
    const onStorage = (e: StorageEvent) => {
      if (e.key === HOLD_KEY_PREFIX + eventId) loadUser();
    };
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, [eventId]);

  // After a purchase, someone can buy again on this page.
  const userId = user?.id;
  const holding = hold !== undefined;
  useEffect(() => {
    if (!userId) return setBooked(0);
    if (holding) return;
    let stopped = false;
    // Without an answer, the server still refuses what is too much.
    api.listOrders().then((orders) => !stopped && setBooked(countBooked(orders, eventId)), () => {});
    return () => {
      stopped = true;
    };
  }, [userId, holding, eventId]);

  const maxSeats = event ? Math.max(0, Math.min(event.max_seats_per_hold, event.max_seats_per_user - booked)) : 0;
  const toggle = useCallback((seatId: number) => {
    setNotice(undefined);
    setFound(undefined);
    const after = new Set(latestSelected.current);
    if (!after.delete(seatId) && after.size < maxSeats) after.add(seatId);
    select(after);
  }, [maxSeats, select]);

  /** Chooses free seats side by side, and others than those that are chosen now. */
  async function findSeats(wanted: Wish) {
    setBusy(true);
    setNotice(undefined);
    try {
      const groups = await api.suggestSeats(eventId, wanted.count, wanted.sectionId);
      const group = groups.find((ids) => ids.some((id) => !latestSelected.current.has(id)));
      if (group) {
        select(new Set(group));
        setFound(wanted);
      } else if (groups.length > 0) {
        setNotice("These are the only ones side by side.");
      } else {
        const section = latestMap.current?.sections.find((s) => s.id === wanted.sectionId);
        setNotice(wanted.count === 1
          ? `No seat is free${section ? ` in ${section.name}` : ""} right now.`
          : `No row${section ? ` in ${section.name}` : ""} has ${wanted.count} free seats side by side. Try fewer, or pick them on the map.`);
      }
    } catch (error) {
      setNotice(isTooMany(error) ? error.message : "The seats could not be looked up. Try again, or pick them on the map.");
    } finally {
      setBusy(false);
    }
  }

  function startAgain() {
    setNotice(undefined);
    setFound(undefined);
    select(NOTHING);
  }

  /** Goes to the waiting page, which comes back here when it's their turn. */
  function waitInLine() {
    saveErrand(eventId, {
      seatIds: [...latestSelected.current],
      eventName: event!.name,
      category: event!.category,
      saleStartsAt: event!.sale_starts_at,
      admitted: false,
    });
    location.replace(waitingPath(eventId));
  }

  /** Holds the selected seats, for someone who is signed in or has just done so. */
  async function holdSeats(justSignedIn?: User) {
    if (justSignedIn) setUser(justSignedIn);
    setBusy(true);
    setNotice(undefined);
    let seatIds: number[] = [];
    try {
      for (let firstTry = true; ; firstTry = false) {
        const token = await enter(eventId);
        if (token === undefined) return waitInLine();
        // Read now, because others can take seats in the meantime.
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
      setFound(undefined);
      select(NOTHING);
    } catch (error) {
      if (isUnanswered(error)) {
        setNotice(isTooMany(error) ? error.message : "The server didn't answer. Try again, you won't hold the seats twice.");
        return;
      }
      attempt.current = undefined;
      const { code, details, message } = error as ApiError;
      if (code === "hold_exists" && details.hold_id) {
        await loadHold(details.hold_id);
        setNotice("You already hold these seats. Release them to pick others.");
      } else if (code === "seat_limit" && details.limit !== undefined && details.booked !== undefined) {
        const left = details.limit - details.booked;
        setBooked(details.booked);
        if (left <= 0) select(NOTHING);
        setNotice(`You already have ${count(details.booked, "seat")} for this show, and one person can have ${details.limit}.${left > 0 ? ` Keep ${left} of these at most.` : ""}`);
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
      dropTakenSeats();
    }
  }

  // Someone just came back from the waiting page. Once is enough: if it fails,
  // they see why and can try again.
  const ready = event !== undefined && seatMap !== undefined;
  const holdAfterWaiting = useEffectEvent(() => void holdSeats());
  useEffect(() => {
    if (!ready) return;
    const errand = readErrand(eventId);
    forgetErrand(eventId);
    if (errand?.admitted) holdAfterWaiting();
  }, [ready, eventId]);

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
    event, seatMap, loadError, user, selected, hold, notice, busy, booked, maxSeats, wish, setWish, found,
    toggle, findSeats, startAgain, holdSeats, signOut, ...payment,
    buyMore: () => setHold(undefined),
  };
}
