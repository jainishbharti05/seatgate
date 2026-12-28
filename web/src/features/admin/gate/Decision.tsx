import { serverNow } from "../../../api/serverClock";
import type { Event, ScanAnswer } from "../../../api/types";
import { clock, dayAndTime, dayKey } from "../../../lib/time";
import type { Shown } from "./useScanner";

/** Whoever gets in has their stub torn off. A refused ticket stays whole. */
export function Decision({ event, answer, past }: Shown & { event: Event }) {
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
