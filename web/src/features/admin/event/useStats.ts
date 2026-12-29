import { useEffect, useState } from "react";
import { adminApi } from "../../../api/admin";
import type { Stats } from "../../../api/types";
import type { Explain } from "../explain";

const REFRESH_MS = 1000;

/** The numbers of an event, again every second. After a failure the last ones stay. */
export function useStats(eventId: string, explain: Explain) {
  const [stats, setStats] = useState<Stats>();
  const [failure, setFailure] = useState("");

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout>;
    let stopped = false;
    // The next request starts only after the last one ended, so a slow server
    // doesn't get more and more of them.
    async function refresh() {
      try {
        const now = await adminApi.getStats(eventId);
        if (stopped) return;
        setStats(now);
        setFailure("");
      } catch (error) {
        if (stopped) return;
        setFailure(explain(error));
      }
      timer = setTimeout(refresh, REFRESH_MS);
    }
    void refresh();
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [eventId, explain]);

  return { stats, failure };
}
