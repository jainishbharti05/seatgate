import { useCallback } from "react";
import { api } from "../../api/shop";
import { money } from "../../lib/money";
import { paths } from "../../lib/paths";
import { dayAndTime } from "../../lib/time";
import type { Explain } from "./explain";
import { RateForm } from "./RateForm";
import { useExplained } from "./useExplained";
import { useStats } from "./useStats";

/** The queue and the sales of one event, and the rate at which people get in. */
export function AdminEventPage({ eventId, explain }: { eventId: string; explain: Explain }) {
  const { data: event, failure: eventFailure } = useExplained(useCallback(() => api.getEvent(eventId), [eventId]), explain);
  const { stats, failure } = useStats(eventId, explain);

  return (
    <>
      <p><a href={paths.admin}>All events</a></p>
      {event && (
        <>
          <h1>{event.name}</h1>
          <p>
            {event.venue}, {event.city}, {dayAndTime(event.starts_at, event.time_zone)}. Sale starts {dayAndTime(event.sale_starts_at, event.time_zone)}.{" "}
            <a href={paths.event(event.id)}>Seat map</a>
          </p>
          <p><a className="link" href={paths.gate(event.id)}>Scan tickets at the entrance</a></p>
        </>
      )}
      {(failure || eventFailure) && <p className="card-error" role="alert">{failure || eventFailure}{stats && " These numbers are old."}</p>}
      {stats && (
        <>
          <h2>Waiting room</h2>
          {stats.queue_length === null && <p role="status">Redis is not answering, so nobody new is let in.</p>}
          <dl className="numbers">
            <Figure name="In line" value={stats.queue_length} />
            <Figure name="Let in during the last 10 minutes" value={stats.admitted_active} />
            <Figure name="Let in per minute" value={stats.admit_per_minute} />
          </dl>
          <RateForm eventId={eventId} rate={stats.admit_per_minute} explain={explain} />
          <h2>Sales</h2>
          <dl className="numbers">
            <Figure name="Available" value={stats.seats.available} />
            <Figure name="Held" value={stats.seats.held} />
            <Figure name="Sold" value={stats.seats.sold} />
            <Figure name="Revenue" value={money(stats.revenue_cents)} />
          </dl>
        </>
      )}
    </>
  );
}

function Figure({ name, value }: { name: string; value: number | string | null }) {
  return (
    <div role="group" aria-label={name}>
      <dt>{name}</dt>
      <dd>{typeof value === "number" ? value.toLocaleString("en-US") : (value ?? "unknown")}</dd>
    </div>
  );
}
