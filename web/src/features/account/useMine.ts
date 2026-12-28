import { useCallback, useEffect, useState } from "react";
import { ApiError, isTooMany, isUnanswered } from "../../api/http";
import { api } from "../../api/shop";
import type { User } from "../../api/types";

type Mine<T> = {
  data?: T;
  user?: User;
  /** What stands in the way of the data. */
  problem?: "signed out" | "missing" | "no answer";
  /** What the server says about the problem, if that helps. */
  message?: string;
};

/** Loads something that belongs to whoever is signed in. Keep `load` the same between renders. */
export function useMine<T>(load: () => Promise<T>) {
  const [state, setState] = useState<Mine<T>>({});

  const reload = useCallback(async () => {
    try {
      const [data, user] = await Promise.all([load(), api.getSession()]);
      setState({ data, user });
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) return setState({ problem: "signed out" });
      // What is already on the page is better than an error.
      if (isUnanswered(error)) {
        const message = isTooMany(error) ? error.message : undefined;
        return setState((before) => (before.data ? { ...before } : { problem: "no answer", message }));
      }
      const user = await api.getSession().catch(() => undefined);
      setState({ problem: "missing", user });
    }
  }, [load]);
  useEffect(() => void reload(), [reload]);

  return { ...state, reload, signOut: () => api.signOut().then(() => setState({ problem: "signed out" }), () => {}) };
}
