import { useEffect, useState, type FormEvent } from "react";
import { api, type Event, type Stats } from "./api";
import { dayAndTime, money } from "./format";

const REFRESH_MS = 1000;

/** The queue and the sales of one event, and the rate at which people get in. */
export function AdminEvent({ eventId, explain }: { eventId: string; explain: (error: unknown) => string }) {
  const [event, setEvent] = useState<Event>();
  const [stats, setStats] = useState<Stats>();
  const [failure, setFailure] = useState("");

  useEffect(() => {
    api.getEvent(eventId).then(setEvent, (error) => setFailure(explain(error)));
  }, [eventId, explain]);

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout>;
    let stopped = false;
    // The next request starts only after the last one ended, so a slow server
    // doesn't get more and more of them.
    async function refresh() {
      try {
        const now = await api.getStats(eventId);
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

  return (
    <>
      <p><a href="/admin">All events</a></p>
      {event && (
        <>
          <h1>{event.name}</h1>
          <p>
            {event.venue}, {event.city}, {dayAndTime(event.starts_at, event.time_zone)}. Sale starts {dayAndTime(event.sale_starts_at, event.time_zone)}.{" "}
            <a href={`/events/${event.id}`}>Seat map</a>
          </p>
          <p><a className="link" href={`/admin/events/${event.id}/gate`}>Scan tickets at the entrance</a></p>
        </>
      )}
      {failure && <p className="card-error" role="alert">{failure}{stats && " These numbers are old."}</p>}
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

function RateForm({ eventId, rate, explain }: { eventId: string; rate: number; explain: (error: unknown) => string }) {
  // Starts with the current rate and then belongs to whoever is typing.
  const [text, setText] = useState(String(rate));
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setNotice("");
    try {
      const { admit_per_minute: now } = await api.setRate(eventId, Number(text));
      setNotice(now === 0 ? "Nobody is let in now." : `The rate is now ${now.toLocaleString("en-US")} per minute.`);
    } catch (error) {
      setNotice(explain(error));
    }
    setBusy(false);
  }

  return (
    <form className="rate" onSubmit={submit}>
      <label className="field">
        New rate
        <input type="number" required min={0} max={100_000} value={text} onChange={(e) => setText(e.target.value)} />
      </label>
      <button type="submit" className="action" disabled={busy}>Change rate</button>
      <p role="status">{notice || "0 lets nobody in."}</p>
    </form>
  );
}
