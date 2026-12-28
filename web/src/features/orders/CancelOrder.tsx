import { useEffect, useRef, useState } from "react";
import { ApiError, isUnanswered } from "../../api/http";
import { serverNow } from "../../api/serverClock";
import { api } from "../../api/shop";
import type { Order } from "../../api/types";
import { money } from "../../lib/money";
import { dayAndTime } from "../../lib/time";
import styles from "./CancelOrder.module.css";

/** Asks once more before it cancels, because there is no way back. */
export function CancelOrder({ order, onChange }: { order: Order; onChange: () => Promise<void> }) {
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [refusal, setRefusal] = useState<string>();
  const question = useRef<HTMLHeadingElement>(null);
  // The button that was just pressed is gone, so the focus goes to the question.
  useEffect(() => {
    if (asking) question.current!.focus();
  }, [asking]);

  const until = dayAndTime(order.event.cancel_until, order.event.time_zone);
  if (serverNow() >= Date.parse(order.event.cancel_until)) {
    return <p className="prose">This order could be cancelled until {until}.</p>;
  }

  async function cancel() {
    setBusy(true);
    setRefusal(undefined);
    try {
      await api.cancelOrder(order.id);
      await onChange();
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) return void onChange(); // signs them in again
      setRefusal(isUnanswered(error) ? "The server didn’t answer. Try again. Doing it twice changes nothing." : (error as Error).message);
    }
    setBusy(false);
  }

  const seats = order.seats.length;
  return (
    <section className={asking ? `panel ${styles.cancel}` : styles.cancel} aria-labelledby="cancel-title">
      {asking ? (
        <>
          <h2 id="cancel-title" ref={question} tabIndex={-1}>Cancel {seats === 1 ? "this seat" : `all ${seats} seats`}?</h2>
          <p>The tickets stop working at once, and {money(order.total_cents)} goes back to your card. You can’t undo this.</p>
          <div className={styles.choice}>
            <button type="button" className="button" disabled={busy} onClick={cancel}>{busy ? "Cancelling…" : "Cancel the order"}</button>
            <button type="button" className="link" disabled={busy} onClick={() => setAsking(false)}>Keep my tickets</button>
          </div>
        </>
      ) : (
        <>
          <h2 id="cancel-title">Can’t make it?</h2>
          <p>
            You can cancel until {until} and get all your money back.
            {seats > 1 && " All seats of the order go back together."}
          </p>
          <button type="button" className="link" onClick={() => setAsking(true)}>Cancel this order</button>
        </>
      )}
      <p className="error" role="alert">{refusal}</p>
    </section>
  );
}
