import { useEffect } from "react";

/** Names the browser tab. Until the name is known, it stays "SeatGate". */
export function usePageTitle(title: string | undefined) {
  useEffect(() => {
    document.title = title ? `${title} | SeatGate` : "SeatGate";
  }, [title]);
}
