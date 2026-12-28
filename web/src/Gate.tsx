import { useEffect, useRef, useState, type FormEvent } from "react";
import { api, isUnanswered, serverNow, type Event, type ScanAnswer } from "./api";
import { Camera } from "./Camera";
import { clock, dayAndTime, dayKey } from "./format";

// A code that was out of sight for this long and comes back was shown again. A
// shorter time would refuse people whose hand shakes.
const GONE_MS = 1500;

type Shown = {
  scanId: string;
  answer: ScanAnswer;
  byCamera: boolean;
  /** The ticket is no longer in front of the camera. */
  past: boolean;
};

/** Scans the tickets of one event at the entrance. */
export function Gate({ eventId, explain }: { eventId: string; explain: (error: unknown) => string }) {
  const [event, setEvent] = useState<Event>();
  const [shown, setShown] = useState<Shown>();
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const [typed, setTyped] = useState("");

  const asking = useRef(false);
  // When each code was last in front of the camera.
  const seen = useRef(new Map<string, number>());
  // Scans without an answer. The server may have done them, so the same ticket
  // must be sent with the same id, or it would count as used.
  const unanswered = useRef(new Map<string, string>());

  useEffect(() => {
    api.getEvent(eventId).then(
      (loaded) => {
        document.title = `Entrance, ${loaded.name} | SeatGate`;
        setEvent(loaded);
      },
      (error) => setFailure(explain(error)),
    );
  }, [eventId, explain]);

  async function scan(text: string, byCamera: boolean): Promise<ScanAnswer | undefined> {
    if (asking.current) return;
    asking.current = true;
    setBusy(true);
    const code = text.toUpperCase().replace(/[\s-]/g, "");
    const scanId = unanswered.current.get(code) ?? crypto.randomUUID();
    unanswered.current.set(code, scanId);
    try {
      const answer = await api.scanTicket(eventId, scanId, code);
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

  async function submit(e: FormEvent) {
    e.preventDefault();
    const answer = await scan(typed, false);
    if (answer?.result === "admitted") setTyped("");
  }

  return (
    <>
      <p><a href={`/admin/events/${eventId}`}>Queue and sales</a></p>
      {event && (
        <>
          <h1 className="gate-title">{event.name}</h1>
          <p>{event.venue}, {event.city}, {dayAndTime(event.starts_at, event.time_zone)}</p>
          <div className="gate">
            <Camera onFrame={look} />
            <div>
              {failure && <p className="gate-failure" role="alert">{failure}</p>}
              <div role="status" aria-busy={busy}>
                {shown ? <Decision key={shown.scanId} event={event} {...shown} /> : !failure && <p className="gate-ready">Hold a ticket's QR code in front of the camera, or type the 16 characters below it.</p>}
              </div>
              <form className="gate-code" onSubmit={submit}>
                <label className="field">
                  Ticket code
                  <input
                    required maxLength={40} autoComplete="off" autoCapitalize="characters" autoCorrect="off" spellCheck={false}
                    value={typed} onChange={(e) => setTyped(e.target.value)}
                  />
                </label>
                <button type="submit" className="action" disabled={busy}>Check ticket</button>
              </form>
            </div>
          </div>
        </>
      )}
      {!event && failure && <p className="card-error" role="alert">{failure}</p>}
    </>
  );
}

/** Whoever gets in has their stub torn off. A refused ticket stays whole. */
function Decision({ event, answer, past }: Shown & { event: Event }) {
  const [verdict, reason] = explainAnswer(answer, event);
  const admitted = answer.result === "admitted";
  return (
    <div className={`ticket pass decision ${admitted ? `torn paper-${event.category}` : "refused"} ${past ? "past" : ""}`}>
      <div className="ticket-main">
        <h2>{verdict}</h2>
        <p>{reason}</p>
      </div>
      {"seat" in answer && (
        <div className="ticket-end">
          <p className="big">Row {answer.seat.row}, seat {answer.seat.number}</p>
          <p>{answer.seat.section}</p>
        </div>
      )}
    </div>
  );
}

function explainAnswer(answer: ScanAnswer, { time_zone: zone }: Event): [verdict: string, reason: string] {
  switch (answer.result) {
    case "admitted":
      return ["Let in", "This ticket is now used."];
    case "already_used": {
      const today = dayKey(answer.used_at, zone) === dayKey(new Date(serverNow()).toISOString(), zone);
      return ["Already used", `Someone came in with this ticket ${today ? `at ${clock(answer.used_at, zone)}` : `on ${dayAndTime(answer.used_at, zone)}`}.`];
    }
    case "other_event": {
      const { name, venue, city, starts_at, time_zone } = answer.event;
      return ["Wrong event", `This ticket is for ${name}, ${venue}, ${city}, ${dayAndTime(starts_at, time_zone)}.`];
    }
    case "not_valid":
      return ["Not valid", "There is no paid ticket with this code. If you typed it, check each character."];
  }
}
