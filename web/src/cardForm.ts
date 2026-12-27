export type CardFormProps = {
  clientSecret: string;
  amountCents: number;
  /** The bank has reserved the money. The booking follows. */
  onAuthorized: () => void;
};

/** True once the card needs nothing more from the shopper. */
export const isAuthorized = (status: string | undefined) => status === "requires_capture" || status === "succeeded";
