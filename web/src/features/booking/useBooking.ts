import { useCallback, useEffect, useEffectEvent, useRef, useState } from "react";
import { ApiError, isTooMany, isUnanswered } from "../../api/http";
import { api } from "../../api/shop";
import type { SeatMap, User } from "../../api/types";
import { paths } from "../../lib/paths";
import { count } from "../../lib/text";
import { enter, forgetAdmission } from "../waiting/admission";
import { forgetErrand, readErrand, saveErrand } from "../waiting/errand";
import { useEventSeats } from "./useEventSeats";
import { useHold } from "./useHold";
import { useSeatChoice, type Wish } from "./useSeatChoice";
import { useShopper } from "./useShopper";

export type Booking = ReturnType<typeof useBooking>;

const freeSeats = (map: SeatMap) =>
  new Set(map.sections.flatMap((s) => s.rows.flatMap((r) => r.seats.filter((x) => x.state === "available").map((x) => x.id))));

/** Why no seats were found side by side. */
function nothingFound(wanted: Wish, map: SeatMap | undefined): string {
  const section = map?.sections.find((s) => s.id === wanted.sectionId);
  const where = section ? ` in ${section.name}` : "";
  return wanted.count === 1
    ? `No seat is free${where} right now.`
    : `No row${where} has ${wanted.count} free seats side by side. Try fewer, or pick them on the map.`;
}

/**
 * Everything the event page can do. It puts four parts together: useEventSeats
 * has the map, useShopper who the visitor is, useSeatChoice which seats they
 * choose, and useHold what happens from the hold to the booking.
 */
export function useBooking(eventId: string) {
  const [notice, setNotice] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [wish, setWish] = useState<Wish>({ count: 2 });

  // The last attempt to hold seats, kept until the server has clearly
  // answered. Trying the same seats again then uses the same key, so an answer
  // that got lost can't turn into "taken" by the visitor's own hold.
  const attempt = useRef<{ key: string; seats: string }>(undefined);

  // Someone who comes from the waiting page has already chosen seats.
  const { selected, latest: latestSelected, found, choose } = useSeatChoice(() => readErrand(eventId)?.seatIds ?? []);
  const { event, seatMap, loadError, latestMap } = useEventSeats(eventId, dropTakenSeats);
  const { hold, setHold, loadHold, ...payment } = useHold(eventId, { setBusy, setNotice, onFound: () => choose([]) });
  const { user, setUser, booked, setBooked } = useShopper(eventId, hold !== undefined);

  /** Takes seats out of the choice that others got first. */
  function dropTakenSeats() {
    if (!latestMap.current || attempt.current) return; // the visitor's own request may have taken them
    const free = freeSeats(latestMap.current);
    const left = [...latestSelected.current].filter((id) => free.has(id));
    const gone = latestSelected.current.size - left.length;
    if (gone === 0) return;
    choose(left, found);
    setNotice(`Someone else just took ${count(gone, "seat")} you had chosen.`);
  }

  const maxSeats = event ? Math.max(0, Math.min(event.max_seats_per_hold, event.max_seats_per_user - booked)) : 0;
  const toggle = useCallback((seatId: number) => {
    setNotice(undefined);
    const after = new Set(latestSelected.current);
    if (!after.delete(seatId) && after.size < maxSeats) after.add(seatId);
    choose(after);
  }, [maxSeats, latestSelected, choose]);

  /** Chooses free seats side by side, and others than those that are chosen now. */
  async function findSeats(wanted: Wish) {
    setBusy(true);
    setNotice(undefined);
    try {
      const groups = await api.suggestSeats(eventId, wanted.count, wanted.sectionId);
      const group = groups.find((ids) => ids.some((id) => !latestSelected.current.has(id)));
      if (group) choose(group, wanted);
      else setNotice(groups.length > 0 ? "These are the only ones side by side." : nothingFound(wanted, latestMap.current));
    } catch (error) {
      setNotice(isTooMany(error) ? error.message : "The seats could not be looked up. Try again, or pick them on the map.");
    } finally {
      setBusy(false);
    }
  }

  function startAgain() {
    setNotice(undefined);
    choose([]);
  }

  /** Goes to the waiting page, which comes back here when it's their turn. */
  function waitInLine() {
    saveErrand(eventId, {
      seatIds: [...latestSelected.current],
      eventName: event!.name,
      category: event!.category,
      artwork: event!.artwork,
      saleStartsAt: event!.sale_starts_at,
      admitted: false,
    });
    location.replace(paths.waiting(eventId));
  }

  /**
   * Asks for the chosen seats. Returns false if there is nothing to hold: the
   * visitor has to wait, or others took all of their seats. Throws if the server refuses.
   */
  async function requestHold(): Promise<boolean> {
    for (let firstTry = true; ; firstTry = false) {
      const token = await enter(eventId);
      if (token === undefined) {
        waitInLine();
        return false;
      }
      // Read now, because others can take seats in the meantime.
      const seatIds = [...latestSelected.current].sort((a, b) => a - b);
      if (seatIds.length === 0) {
        setNotice("It's your turn. The seats you had chosen are gone, so pick others.");
        return false;
      }
      const seats = seatIds.join();
      if (attempt.current?.seats !== seats) attempt.current = { key: crypto.randomUUID(), seats };
      try {
        setHold(await api.createHold(eventId, seatIds, attempt.current.key, token));
        return true;
      } catch (error) {
        const refused = error instanceof ApiError && error.code.startsWith("admission_");
        if (refused) forgetAdmission(eventId);
        if (!refused || !firstTry) throw error;
        attempt.current = undefined;
      }
    }
  }

  /** Says why the server refused a hold, and corrects what the page got wrong. */
  async function explainRefusal({ code, details, message }: ApiError) {
    if (code === "hold_exists" && details.hold_id) {
      await loadHold(details.hold_id);
      setNotice("You already hold these seats. Release them to pick others.");
    } else if (code === "seat_limit" && details.limit !== undefined && details.booked !== undefined) {
      const left = details.limit - details.booked;
      setBooked(details.booked);
      if (left <= 0) choose([]);
      setNotice(`You already have ${count(details.booked, "seat")} for this show, and one person can have ${details.limit}.${left > 0 ? ` Keep ${left} of these at most.` : ""}`);
    } else if (code === "seats_unavailable") {
      const asked = latestSelected.current.size;
      setNotice(`${asked === 1 ? "This seat was" : `One or more of these ${count(asked, "seat")} was`} just taken. Pick again.`);
    } else if (code === "unauthenticated") {
      setUser(undefined);
      setNotice("Your sign-in has ended. Enter your email again.");
    } else {
      setNotice(message);
    }
  }

  /** Holds the selected seats, for someone who is signed in or has just done so. */
  async function holdSeats(justSignedIn?: User) {
    if (justSignedIn) setUser(justSignedIn);
    setBusy(true);
    setNotice(undefined);
    try {
      if (!(await requestHold())) return;
      attempt.current = undefined;
      choose([]);
    } catch (error) {
      if (isUnanswered(error)) {
        setNotice(isTooMany(error) ? error.message : "The server didn't answer. Try again, you won't hold the seats twice.");
        return;
      }
      attempt.current = undefined;
      await explainRefusal(error as ApiError);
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
