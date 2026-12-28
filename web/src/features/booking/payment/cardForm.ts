export type CardFormProps = {
  clientSecret: string;
  amountCents: number;
  /** The bank has reserved the money. The booking follows. */
  onAuthorized: () => void;
};

export const CARD_FORM_ERROR = "The card form could not be loaded. Check your connection and reload the page. Your seats stay held until the timer ends.";

/** True once the card needs nothing more from the shopper. */
export const isAuthorized = (status: string | undefined) => status === "requires_capture" || status === "succeeded";
