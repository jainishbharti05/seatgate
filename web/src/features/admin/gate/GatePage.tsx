import { useCallback, useState, type FormEvent } from "react";
import { api } from "../../../api/shop";
import { paths } from "../../../lib/paths";
import { dayAndTime } from "../../../lib/time";
import { usePageTitle } from "../../../lib/usePageTitle";
import type { Explain } from "../explain";
import { useExplained } from "../useExplained";
import { Camera } from "./Camera";
import answerStyles from "./answer.module.css";
import { Decision } from "./Decision";
import styles from "./GatePage.module.css";
import { useScanner } from "./useScanner";

/** Scans the tickets of one event at the entrance. */
export function GatePage({ eventId, explain }: { eventId: string; explain: Explain }) {
  const { data: event, failure: eventFailure } = useExplained(useCallback(() => api.getEvent(eventId), [eventId]), explain);
  const { shown, busy, failure, scan, look } = useScanner(eventId, explain);
  const [typed, setTyped] = useState("");
  usePageTitle(event ? `Entrance, ${event.name}` : "Admin");

  async function submit(e: FormEvent) {
    e.preventDefault();
    const answer = await scan(typed, false);
    if (answer?.result === "admitted") setTyped("");
  }

  return (
    <>
      <a className="link" href={paths.adminEvent(eventId)}>Queue and sales</a>
      {event && (
        <>
          <h1 className={styles.name}>{event.name}</h1>
          <p className="quiet">{event.venue}, {event.city}, {dayAndTime(event.starts_at, event.time_zone)}</p>
          <div className={styles.gate}>
            <div className={styles.answer}>
              {failure && <p className={answerStyles.failure} role="alert">{failure}</p>}
              <div role="status" aria-busy={busy}>
                {shown ? (
                  <Decision key={shown.scanId} event={event} {...shown} />
                ) : (
                  !failure && (
                    <div className={answerStyles.ready}>
                      <h2>Ready</h2>
                      <p>Hold a ticket’s QR code in front of the camera, or type the 16 characters below it.</p>
                    </div>
                  )
                )}
              </div>
            </div>
            <div className={styles.input}>
              <Camera onFrame={look} />
              <form className={styles.code} onSubmit={submit}>
                <label className="field">
                  Ticket code
                  <input
                    required maxLength={40} autoComplete="off" autoCapitalize="characters" autoCorrect="off" spellCheck={false}
                    value={typed} onChange={(e) => setTyped(e.target.value)}
                  />
                </label>
                <button type="submit" className="button" disabled={busy}>Check ticket</button>
              </form>
            </div>
          </div>
        </>
      )}
      {eventFailure && <p className="error" role="alert">{eventFailure}</p>}
    </>
  );
}
