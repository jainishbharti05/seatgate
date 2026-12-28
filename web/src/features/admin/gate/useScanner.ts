import { useRef, useState } from "react";
import { adminApi } from "../../../api/admin";
import { isUnanswered } from "../../../api/http";
import type { ScanAnswer } from "../../../api/types";
import type { Explain } from "../explain";

// A code that was out of sight for this long and comes back was shown again. A
// shorter time would refuse people whose hand shakes.
const GONE_MS = 1500;

export type Shown = {
  scanId: string;
  answer: ScanAnswer;
  byCamera: boolean;
  /** The ticket is no longer in front of the camera. */
  past: boolean;
};

/** Sends codes to the server, one at a time, and keeps the last answer. */
export function useScanner(eventId: string, explain: Explain) {
  const [shown, setShown] = useState<Shown>();
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const asking = useRef(false);
  // When each code was last in front of the camera.
  const seen = useRef(new Map<string, number>());
  // Scans without an answer. The server may have done them, so the same ticket
  // must be sent with the same id, or it would count as used.
  const unanswered = useRef(new Map<string, string>());

  /** Returns the answer, or nothing if there is none yet. */
  async function scan(text: string, byCamera: boolean): Promise<ScanAnswer | undefined> {
    if (asking.current) return;
    asking.current = true;
    setBusy(true);
    const code = text.toUpperCase().replace(/[\s-]/g, "");
    const scanId = unanswered.current.get(code) ?? crypto.randomUUID();
    unanswered.current.set(code, scanId);
    try {
      const answer = await adminApi.scanTicket(eventId, scanId, code);
      unanswered.current.delete(code);
      setShown({ scanId, answer, byCamera, past: false });
      setFailure("");
      return answer;
    } catch (error) {
      setShown(undefined);
      setFailure(`${explain(error)} Don't let this person in yet.`);
      // The camera tries again while it still sees the ticket.
      if (isUnanswered(error)) seen.current.delete(text);
    } finally {
      asking.current = false;
      setBusy(false);
    }
  }

  /** Takes what the camera sees in each picture, or undefined for no code. */
  function look(text: string | undefined) {
    const now = performance.now();
    for (const [code, at] of seen.current) if (now - at > GONE_MS) seen.current.delete(code);
    if (text === undefined) {
      if (seen.current.size === 0 && !asking.current) setShown((s) => (s?.byCamera && !s.past ? { ...s, past: true } : s));
      return;
    }
    const isNew = !seen.current.has(text);
    if (isNew && asking.current) return; // it gets its turn after this one
    seen.current.set(text, now);
    if (isNew) void scan(text, true);
  }

  return { shown, busy, failure, scan, look };
}
