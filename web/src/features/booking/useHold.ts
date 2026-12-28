import { useCallback, useEffect, useEffectEvent, useState } from "react";
import { ApiError, isTooMany, isUnanswered } from "../../api/http";
import { serverNow } from "../../api/serverClock";
import { api } from "../../api/shop";
import type { Checkout, Hold } from "../../api/types";
import { browserStorage } from "../../lib/storage";

const PAYMENT_POLL_MS = 1000;

/** Where the browser remembers a hold: this and the id of the event. */
export const HOLD_KEY_PREFIX = "seatgate-hold-";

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

/** What a hold needs from the page around it. */
type Page = {
  setBusy: (busy: boolean) => void;
  setNotice: (notice: string | undefined) => void;
  /** The visitor turned out to have a hold already. */
  onFound: () => void;
};

/**
 * The visitor's hold for an event, from the moment they have one until it is
 * booked, released or run out. The browser remembers it, so it survives a reload
 * and shows up in other tabs. The server still decides whether it exists.
 */
export function useHold(eventId: string, { setBusy, setNotice, onFound }: Page) {
  const [hold, setHoldState] = useState<Hold>();
  const [checkout, setCheckout] = useState<Checkout>();
  // The card was accepted, but the server may not have heard about it yet.
  const [authorized, setAuthorized] = useState(false);

  const storageKey = HOLD_KEY_PREFIX + eventId;
  const setHold = useCallback((next: Hold | undefined) => {
    setHoldState(next);
    if (!next) {
      setCheckout(undefined);
      setAuthorized(false);
    }
    if (next) browserStorage.set(storageKey, next.id);
    else browserStorage.remove(storageKey);
  }, [storageKey]);

  async function loadHold(holdId: string) {
    try {
      const found = await api.getHold(holdId);
      setHold(isMine(found) ? found : undefined);
      if (isMine(found)) onFound();
    } catch (error) {
      if (!isUnanswered(error)) setHold(undefined);
    }
  }

  const loadRemembered = useEffectEvent((holdId: string) => void loadHold(holdId));
  useEffect(() => {
    const remembered = browserStorage.get(storageKey);
    if (remembered) loadRemembered(remembered);
    // Another tab held or released seats.
    const onStorage = (e: StorageEvent) => {
      if (e.key !== storageKey) return;
      if (e.newValue) loadRemembered(e.newValue);
      else setHold(undefined);
    };
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, [storageKey, setHold]);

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
  }, [hold, setHold, setNotice]);

  /** Starts paying, or gets the same payment again. */
  async function startCheckout(current: Hold) {
    setBusy(true);
    setNotice(undefined);
    try {
      const started = await api.checkout(current.id, crypto.randomUUID());
      setHold({ ...current, status: "paying", expires_at: started.expires_at });
      setCheckout(started);
    } catch (error) {
      if (isUnanswered(error)) {
        setNotice(`${isTooMany(error) ? error.message : "The payment could not be started, so please try again."} Your seats are still held.`);
      } else if ((error as ApiError).code === "already_booked") {
        await loadHold(current.id);
      } else {
        setNotice((error as ApiError).message);
        if ((error as ApiError).code === "hold_ended") setHold(undefined);
      }
    } finally {
      setBusy(false);
    }
  }

  // After a reload, or in another tab, the card form needs its secret again.
  const payingId = hold?.status === "paying" ? hold.id : undefined;
  const hasCheckout = checkout !== undefined;
  const resumeCheckout = useEffectEvent(() => void startCheckout(hold!));
  useEffect(() => {
    if (payingId && !hasCheckout) resumeCheckout();
  }, [payingId, hasCheckout]);

  async function release() {
    if (!hold) return;
    setBusy(true);
    try {
      await api.releaseHold(hold.id);
      setHold(undefined);
      setNotice("Seats released.");
    } catch (error) {
      if (error instanceof ApiError && error.code === "already_booked") {
        await loadHold(hold.id);
        setNotice("Your payment had already gone through, so the seats are yours.");
        return;
      }
      setNotice("The seats could not be released. Try again, or let the timer run out.");
    } finally {
      setBusy(false);
    }
  }

  return {
    hold, setHold, loadHold, checkout, authorized, release,
    pay: () => hold && startCheckout(hold),
    onAuthorized: useCallback(() => setAuthorized(true), []),
  };
}
