import { duration } from "../../../lib/time";

/** How long the line takes if nobody else joins it. Nothing if there is no line. */
export function clearsIn(waiting: number, perMinute: number): string {
  if (waiting === 0) return "";
  if (perMinute === 0) return "The line doesn't move, because nobody is let in.";
  const minutes = Math.ceil(waiting / perMinute);
  return `At this rate, everyone in line is let in within ${minutes === 1 ? "a minute" : duration(minutes)}.`;
}
