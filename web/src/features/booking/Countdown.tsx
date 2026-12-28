import { useEffect, useState } from "react";
import { serverNow } from "../../api/serverClock";
import { countdown } from "../../lib/time";

export function Countdown({ until }: { until: string }) {
  const [now, setNow] = useState(serverNow);
  useEffect(() => {
    const timer = setInterval(() => setNow(serverNow()), 250);
    return () => clearInterval(timer);
  }, []);
  const left = Date.parse(until) - now;
  return (
    <p className={left < 60_000 ? "countdown countdown-low" : "countdown"} role="timer" aria-label="Time left">
      {countdown(left)}
    </p>
  );
}
