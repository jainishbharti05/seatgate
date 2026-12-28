import { useState, type FormEvent } from "react";
import { money } from "../../../lib/money";
import { isAuthorized, type CardFormProps } from "./cardForm";
import styles from "./cardForm.module.css";

// Where `make up` starts fakepay. See api/internal/fakepay.
const FAKEPAY = "http://localhost:8090";

/** Pays at fakepay the way Stripe's own form pays at Stripe. */
export default function PracticeForm({ clientSecret, amountCents, onAuthorized }: CardFormProps) {
  const [card, setCard] = useState("pm_card_visa");
  const [working, setWorking] = useState(false);
  const [error, setError] = useState<string>();

  async function submit(e: FormEvent) {
    e.preventDefault();
    setWorking(true);
    setError(undefined);
    try {
      const intentId = clientSecret.split("_secret_")[0];
      const response = await fetch(`${FAKEPAY}/v1/payment_intents/${intentId}/confirm`, {
        method: "POST",
        body: new URLSearchParams({ client_secret: clientSecret, payment_method: card }),
      });
      const answer = await response.json();
      if (isAuthorized(answer.status) || isAuthorized(answer.error?.payment_intent?.status)) return onAuthorized();
      setError(answer.error?.message ?? "The payment did not go through.");
    } catch {
      setError("The payment service is not answering. Try again.");
    }
    setWorking(false);
  }

  return (
    <form className={styles.form} onSubmit={submit}>
      <fieldset disabled={working}>
        <legend>Practice payment. No real card is needed.</legend>
        <label>
          <input type="radio" name="card" checked={card === "pm_card_visa"} onChange={() => setCard("pm_card_visa")} />
          A card that works
        </label>
        <label>
          <input
            type="radio"
            name="card"
            checked={card === "pm_card_visa_chargeDeclined"}
            onChange={() => setCard("pm_card_visa_chargeDeclined")}
          />
          A card that is declined
        </label>
      </fieldset>
      {error && <p className="error" role="alert">{error}</p>}
      <button type="submit" className="button wide" disabled={working}>
        {working ? "Paying…" : `Pay ${money(amountCents)}`}
      </button>
    </form>
  );
}
