import { serverNow } from "../../../api/serverClock";
import type { Event, Stats } from "../../../api/types";
import { isOnSale } from "../../../lib/shows";
import type { Explain } from "../explain";
import { Figure, Figures } from "./Figure";
import { clearsIn } from "./clearsIn";
import { RateForm } from "./RateForm";
import styles from "./WaitingRoom.module.css";

/** Who is in line, and how fast they get in. */
export function WaitingRoom({ event, stats, explain }: { event: Event; stats: Stats; explain: Explain }) {
  const { queue_length: waiting, admitted_active: admitted, admit_per_minute: rate } = stats;
  const clears = waiting !== null && isOnSale(event, serverNow()) && clearsIn(waiting, rate);
  return (
    <section className={`panel ${styles.room}`} aria-labelledby="waiting-room">
      <h2 id="waiting-room">Waiting room</h2>
      {waiting === null && <p role="status">Redis is not answering, so nobody new is let in.</p>}
      <Figures>
        <Figure name="In line" value={waiting} />
        <Figure name="Let in per minute" value={rate} />
      </Figures>
      <Figures>
        <Figure name="Let in during the last 10 minutes" value={admitted} />
      </Figures>
      {clears && <p>{clears}</p>}
      <RateForm eventId={event.id} rate={rate} explain={explain} />
    </section>
  );
}
