import { Elements, PaymentElement, useElements, useStripe } from "@stripe/react-stripe-js";
import type { Appearance, Stripe } from "@stripe/stripe-js";
// The "pure" version loads Stripe's script only when asked to.
import { loadStripe } from "@stripe/stripe-js/pure";
import { useEffect, useState, type FormEvent } from "react";
import { money } from "../../../lib/money";
import { useTheme } from "../../../theme/useTheme";
import { CARD_FORM_ERROR, isAuthorized, type CardFormProps } from "./cardForm";

// The fields are in Stripe's own frame, so our stylesheet can't reach them.
// These are its colours --ink, --alert and --bg.
const look = (ink: string, alert: string, paper: string): Appearance => ({
  theme: "flat",
  variables: {
    colorPrimary: ink,
    colorText: ink,
    colorDanger: alert,
    colorBackground: paper,
    borderRadius: "3px",
    fontFamily: "sans-serif",
  },
  rules: { ".Input": { border: `1px solid ${ink}` } },
});
const APPEARANCE = {
  light: look("#17161a", "#a3203f", "#ffffff"),
  dark: look("#f2f0f4", "#ff9db0", "#17161a"),
};

/** The card goes from Stripe's frame to Stripe. We never see it. */
export default function StripeForm(props: CardFormProps) {
  const { clientSecret, onAuthorized } = props;
  const [stripe, setStripe] = useState<Stripe>();
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let stopped = false;
    async function load() {
      const loaded = await loadStripe(import.meta.env.VITE_STRIPE_PUBLISHABLE_KEY);
      // After a reload the card may already be authorized, and then Stripe
      // refuses to show a form.
      const { paymentIntent } = await loaded!.retrievePaymentIntent(clientSecret);
      if (stopped) return;
      if (isAuthorized(paymentIntent?.status)) onAuthorized();
      else setStripe(loaded!);
    }
    load().catch(() => !stopped && setFailed(true));
    return () => {
      stopped = true;
    };
  }, [clientSecret, onAuthorized]);

  const theme = useTheme();

  if (failed) return <p className="card-error" role="alert">{CARD_FORM_ERROR}</p>;
  if (!stripe) return <p>Loading the card form…</p>;
  return (
    <Elements stripe={stripe} options={{ clientSecret, appearance: APPEARANCE[theme] }}>
      <CardFields {...props} />
    </Elements>
  );
}

function CardFields({ amountCents, onAuthorized }: CardFormProps) {
  const stripe = useStripe();
  const elements = useElements();
  const [ready, setReady] = useState(false);
  const [working, setWorking] = useState(false);
  const [error, setError] = useState<string>();

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!stripe || !elements) return;
    setWorking(true);
    setError(undefined);
    try {
      const { error: refusal, paymentIntent } = await stripe.confirmPayment({
        elements,
        // Cards that need the bank's approval normally ask in a window on this
        // page. The address is for banks that insist on their own.
        redirect: "if_required",
        confirmParams: { return_url: location.origin + location.pathname },
      });
      if (isAuthorized(paymentIntent?.status) || isAuthorized(refusal?.payment_intent?.status)) return onAuthorized();
      setError(refusal?.message ?? "The payment did not go through. Try again or use another card.");
    } catch {
      setError("Stripe is not answering. Try again, you won't pay twice.");
    }
    setWorking(false);
  }

  return (
    <form className="card-form" onSubmit={submit}>
      <PaymentElement
        options={{ layout: "tabs", wallets: { applePay: "never", googlePay: "never", link: "never" } }}
        onReady={() => setReady(true)}
        onLoadError={() => setError(CARD_FORM_ERROR)}
      />
      {error && <p className="card-error" role="alert">{error}</p>}
      <button type="submit" className="action" disabled={!ready || working}>
        {working ? "Paying…" : `Pay ${money(amountCents)}`}
      </button>
    </form>
  );
}
