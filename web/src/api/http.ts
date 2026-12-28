import { learnServerTime } from "./serverClock";

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly details: { hold_id?: string; limit?: number; booked?: number } = {},
    /** How long the server wants us to wait before we ask again. */
    readonly retryAfterMs?: number,
  ) {
    super(message);
  }
}

/** The server refused, because this visitor or everyone together asks too much. */
export const isTooMany = (error: unknown): error is ApiError => error instanceof ApiError && error.status === 429;

/**
 * True when the server didn't decide about what we asked, so the same request
 * can still succeed later. Without an answer, it may even have done it.
 */
export function isUnanswered(error: unknown): boolean {
  return !(error instanceof ApiError) || error.status >= 500 || isTooMany(error);
}

const RETRY_DELAYS_MS = [500, 1500];
// How long a visitor can look at "One moment…" while the server says to wait.
const LONGEST_WAIT_MS = 15_000;

/**
 * Sends a request, and sends it again if no clear answer comes back or the
 * server says to come back later. That is safe for every call to our api:
 * creating a hold and starting checkout carry an idempotency key, a new event, a
 * sign-in code and a scan at the gate have their id, and most others have the
 * same effect once or many times. Only a code for signing in works once. If that
 * answer gets lost, the visitor has to ask for a new code.
 */
export async function request<T>(method: string, path: string, body?: unknown, headers?: Record<string, string>): Promise<T> {
  const start = Date.now();
  for (let lost = 0; ; ) {
    try {
      return await send<T>(method, path, body, headers);
    } catch (error) {
      if (!isUnanswered(error)) throw error;
      let delay = RETRY_DELAYS_MS[lost];
      if (isTooMany(error)) {
        // Up to half a second more, so that not everyone comes back together.
        delay = (error.retryAfterMs ?? 1000) + Math.random() * 500;
        if (Date.now() + delay > start + LONGEST_WAIT_MS) throw error;
      } else {
        lost++;
      }
      if (delay === undefined) throw error;
      await new Promise((resolve) => setTimeout(resolve, delay));
    }
  }
}

async function send<T>(method: string, path: string, body?: unknown, headers?: Record<string, string>): Promise<T> {
  const response = await fetch("/api" + path, {
    method,
    headers: body === undefined ? headers : { "Content-Type": "application/json", ...headers },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: AbortSignal.timeout(10_000),
  });
  learnServerTime(response);
  if (response.status === 204) return undefined as T;
  if (response.ok) return (await response.json()) as T;

  // A proxy in between can answer with something that isn't our JSON.
  const failure = await response.json().then(
    (json) => json?.error,
    () => undefined,
  );
  throw new ApiError(
    response.status,
    failure?.code ?? "unavailable",
    failure?.message ?? "The service is not answering.",
    failure?.details,
    Number(response.headers.get("Retry-After")) * 1000 || undefined,
  );
}

/** For a value in a path. */
export const id = encodeURIComponent;
