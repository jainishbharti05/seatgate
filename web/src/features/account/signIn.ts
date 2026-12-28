import { ApiError, isTooMany, isUnanswered } from "../../api/http";
import { api } from "../../api/shop";
import { tabStorage } from "../../lib/storage";

/** A code that was sent. The id belongs to it and is needed to use it. */
export type SentCode = { id: string; email: string };

const KEY = "seatgate-code";

/**
 * The code that this tab waits for. Phones reload a tab after a look into the
 * mail app, and the code must still work then.
 */
export function readSentCode(): SentCode | undefined {
  const saved = tabStorage.getJson(KEY) as Partial<SentCode> | null;
  return typeof saved?.id === "string" && typeof saved.email === "string" ? { id: saved.id, email: saved.email } : undefined;
}

export function saveSentCode(sent: SentCode | undefined) {
  if (sent) tabStorage.set(KEY, JSON.stringify(sent));
  else tabStorage.remove(KEY);
}

// The last request without a clear answer. It may have sent an email, and
// asking again with the same id makes the code in that email work.
let unanswered: SentCode | undefined;

export async function sendCode(email: string): Promise<SentCode> {
  const asked = unanswered?.email === email ? unanswered : { id: crypto.randomUUID(), email };
  unanswered = asked;
  try {
    await api.requestCode(asked.id, asked.email);
  } catch (error) {
    if (!isUnanswered(error)) unanswered = undefined;
    throw error;
  }
  unanswered = undefined;
  saveSentCode(asked);
  return asked;
}

/** What to tell someone when a step of signing in failed. */
export function explainSignIn(error: unknown): string {
  if (error instanceof ApiError && (isTooMany(error) || !isUnanswered(error))) return error.message;
  return "The server didn't answer. Try again.";
}
