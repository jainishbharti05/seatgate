import { useEffect, useState } from "react";

type Loaded<T> = { data?: T; error?: unknown };

/** Loads something once when the page opens. Keep `load` the same between renders. */
export function useLoaded<T>(load: () => Promise<T>): Loaded<T> {
  const [state, setState] = useState<Loaded<T>>({});
  useEffect(() => {
    let stopped = false;
    load().then(
      (data) => !stopped && setState({ data }),
      (error: unknown) => !stopped && setState({ error }),
    );
    return () => {
      stopped = true;
    };
  }, [load]);
  return state;
}
