import { useState, type FormEvent } from "react";
import { adminApi } from "../../../api/admin";
import type { Explain } from "../explain";
import styles from "./RateForm.module.css";

/** Changes how many people the waiting room lets in. */
export function RateForm({ eventId, rate, explain }: { eventId: string; rate: number; explain: Explain }) {
  // Starts with the current rate and then belongs to whoever is typing. It also
  // stays when nobody is let in, so that one press brings the old rate back.
  const [text, setText] = useState(String(rate));
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");

  async function change(perMinute: number) {
    setBusy(true);
    setNotice("");
    try {
      const { admit_per_minute: now } = await adminApi.setRate(eventId, perMinute);
      setNotice(now === 0 ? "Nobody is let in now." : `The rate is now ${now.toLocaleString("en-US")} per minute.`);
    } catch (error) {
      setNotice(explain(error));
    }
    setBusy(false);
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    void change(Number(text));
  }

  return (
    <form className={styles.form} onSubmit={submit}>
      <label className="field">
        New rate
        <input type="number" required min={0} max={100_000} value={text} onChange={(e) => setText(e.target.value)} />
      </label>
      <button type="submit" className="button" disabled={busy}>Change rate</button>
      <button type="button" className="link" disabled={busy || rate === 0} onClick={() => void change(0)}>Let nobody in</button>
      <p role="status">{notice}</p>
    </form>
  );
}
