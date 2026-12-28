import { useEffect, useState } from "react";
import { api } from "../../api/shop";
import type { Order, User } from "../../api/types";
import { HOLD_KEY_PREFIX } from "./useHold";

/** Someone's seats for an event. The server counts the same way, and has the last word. */
export const countBooked = (orders: Order[], eventId: string) =>
  orders
    .filter((order) => order.event.id === eventId && (order.status === "confirmed" || order.status === "pending_capture"))
    .reduce((sum, order) => sum + order.seats.length, 0);

/** Who the visitor is, and how many seats they have already bought for this event. */
export function useShopper(eventId: string, holding: boolean) {
  const [user, setUser] = useState<User>();
  const [booked, setBooked] = useState(0);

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

  // Again after a hold has ended, because it can have become a purchase.
  const userId = user?.id;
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

  return { user, setUser, booked, setBooked };
}
