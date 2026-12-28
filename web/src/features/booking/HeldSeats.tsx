import { lazy, Suspense, useEffect, useRef } from "react";
import type { Checkout, Event, Hold, Section } from "../../api/types";
import { ErrorBoundary } from "../../components/ErrorBoundary";
import { count } from "../../lib/text";
import { Countdown } from "./Countdown";
import { OrderSummary } from "./OrderSummary";
import styles from "./HeldSeats.module.css";
import { CARD_FORM_ERROR } from "./payment/cardForm";

// Stripe's code is loaded only when someone pays. Without a key, as after
// `make up`, a form for our own stand-in takes its place.
const CardForm = import.meta.env.VITE_STRIPE_PUBLISHABLE_KEY
  ? lazy(() => import("./payment/StripeForm"))
  : lazy(() => import("./payment/PracticeForm"));

/** The seats are the visitor's until the timer ends, and here they pay. */
export function HeldSeats({ hold, event, email, checkout, sections, busy, onPay, onAuthorized, onRelease }: {
  hold: Hold;
  event: Event;
  email: string | undefined;
  checkout: Checkout | undefined;
  sections: Section[];
  busy: boolean;
  onPay: () => void;
  onAuthorized: () => void;
  onRelease: () => void;
}) {
  // On a phone this comes above the seat map, and the visitor may be further down.
  const top = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    // Newer browsers return a promise here, which React must not get as a cleanup.
    top.current!.scrollIntoView({ block: "nearest" });
  }, []);

  return (
    <>
      <h2 ref={top}>{count(hold.seat_ids.length, "seat")} held for you</h2>
      <Countdown key={hold.expires_at} until={hold.expires_at} />
      <OrderSummary event={event} seatIds={hold.seat_ids} sections={sections} email={email} />
      {hold.status === "paying" && checkout ? (
        <ErrorBoundary fallback={<p className="error" role="alert">{CARD_FORM_ERROR}</p>}>
          <Suspense fallback={<p>Loading the card form…</p>}>
            <CardForm clientSecret={checkout.client_secret} amountCents={checkout.amount_cents} onAuthorized={onAuthorized} />
          </Suspense>
        </ErrorBoundary>
      ) : (
        <button type="button" className="button wide" disabled={busy} onClick={onPay}>
          {busy ? "One moment…" : "Go to payment"}
        </button>
      )}
      <button type="button" className={`link ${styles.release}`} disabled={busy} onClick={onRelease}>Release seats</button>
    </>
  );
}
