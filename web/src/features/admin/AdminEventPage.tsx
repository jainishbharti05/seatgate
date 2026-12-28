import { useCallback } from "react";
import { api } from "../../api/shop";
import { money } from "../../lib/money";
import { paths } from "../../lib/paths";
import { dayAndTime } from "../../lib/time";
import styles from "./AdminEventPage.module.css";
import type { Explain } from "./explain";
import { RateForm } from "./RateForm";
import { SeatField } from "./SeatField";
import { useExplained } from "./useExplained";
import { useStats } from "./useStats";

/** The queue and the sales of one event, and the rate at which people get in. */
export function AdminEventPage({ eventId, explain }: { eventId: string; explain: Explain }) {
  const { data: event, failure: eventFailure } = useExplained(useCallback(() => api.getEvent(eventId), [eventId]), explain);
  const { stats, failure } = useStats(eventId, explain);

  return (
    <div className={styles.page}>
      <a className="link" href={paths.admin}>All events</a>
      {event && (
        <div className={styles.head}>
          <div>
            <h1>{event.name}</h1>
            <p className="quiet">
              {event.venue}, {event.city}, {dayAndTime(event.starts_at, event.time_zone)}. Sale starts {dayAndTime(event.sale_starts_at, event.time_zone)}.
            </p>
          </div>
          <a className="link" href={paths.event(event.id)}>Seat map</a>
          <a className="button" href={paths.gate(event.id)}>Scan tickets at the entrance</a>
        </div>
      )}
      {(failure || eventFailure) && <p className="error" role="alert">{failure || eventFailure}{stats && " These numbers are old."}</p>}
      {stats && (
        <div className={styles.parts}>
          <section aria-labelledby="sales">
            <h2 id="sales">Sales</h2>
            <SeatField seats={stats.seats} />
            <dl className={styles.figures}>
              <Figure name="Sold" value={stats.seats.sold} mark={styles.sold} />
              <Figure name="Held" value={stats.seats.held} mark={styles.held} />
              <Figure name="Available" value={stats.seats.available} mark={styles.available} />
              <Figure name="Revenue" value={money(stats.revenue_cents)} />
            </dl>
          </section>
          <section aria-labelledby="waiting-room">
            <h2 id="waiting-room">Waiting room</h2>
            {stats.queue_length === null && <p role="status">Redis is not answering, so nobody new is let in.</p>}
            <dl className={styles.figures}>
              <Figure name="In line" value={stats.queue_length} />
              <Figure name="Let in during the last 10 minutes" value={stats.admitted_active} />
              <Figure name="Let in per minute" value={stats.admit_per_minute} />
            </dl>
            <RateForm eventId={eventId} rate={stats.admit_per_minute} explain={explain} />
          </section>
        </div>
      )}
    </div>
  );
}

function Figure({ name, value, mark }: { name: string; value: number | string | null; /** The class of its seat in the picture. */ mark?: string }) {
  return (
    <div role="group" aria-label={name}>
      <dt>{mark && <i className={mark} />}{name}</dt>
      <dd>{typeof value === "number" ? value.toLocaleString("en-US") : (value ?? "unknown")}</dd>
    </div>
  );
}
