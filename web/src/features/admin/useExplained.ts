import { useEffect, useState } from "react";
import type { Explain } from "./explain";

/** Loads something for an admin page. Keep both arguments the same between renders. */
export function useExplained<T>(load: () => Promise<T>, explain: Explain) {
  const [data, setData] = useState<T>();
  const [failure, setFailure] = useState("");
  useEffect(() => {
    load().then(setData, (error: unknown) => setFailure(explain(error)));
  }, [load, explain]);
  return { data, failure };
}
