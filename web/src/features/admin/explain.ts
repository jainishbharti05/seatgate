import { ApiError } from "../../api/http";

/**
 * Says what went wrong. Every admin page gives its errors to this, because a
 * session that has ended leads to the sign-in form.
 */
export type Explain = (error: unknown) => string;

export const isSignedOut = (error: unknown) => error instanceof ApiError && error.status === 401;

export const messageOf = (error: unknown) =>
  error instanceof ApiError ? error.message : "The service is not answering. Try again in a moment.";
