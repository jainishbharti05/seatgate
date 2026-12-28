import { useState, type FormEvent } from "react";
import { api } from "../../api/shop";
import type { User } from "../../api/types";
import { explainSignIn, readSentCode, saveSentCode, sendCode } from "./signIn";

/** Only in the local system, where a mail server in Docker catches all emails. */
const MAILBOX = import.meta.env.VITE_MAILBOX_URL;

/** Signs in with a code by email. The last button says what happens after it. */
export function SignInForm({ why, action, busy, onSignedIn }: {
  why: string;
  action: string;
  busy: boolean;
  onSignedIn: (user: User) => void;
}) {
  const [sent, setSent] = useState(readSentCode);
  const [email, setEmail] = useState(sent?.email ?? "");
  // Not after a reload, where the visitor is still choosing seats.
  const [justSent, setJustSent] = useState(false);
  const [code, setCode] = useState("");
  const [working, setWorking] = useState(false);
  const [failure, setFailure] = useState("");
  const [news, setNews] = useState("");
  const disabled = busy || working;

  async function attempt(step: () => Promise<void>) {
    setWorking(true);
    setFailure("");
    setNews("");
    try {
      await step();
    } catch (error) {
      setFailure(explainSignIn(error));
    }
    setWorking(false);
  }

  const send = (again: boolean) =>
    attempt(async () => {
      setSent(await sendCode(email.trim()));
      setJustSent(true);
      setCode("");
      if (again) setNews("A new code is on its way. The earlier one no longer works here.");
    });

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!sent) return void send(false);
    void attempt(async () => {
      const user = await api.signIn(sent.id, code);
      saveSentCode(undefined);
      onSignedIn(user);
    });
  }

  function useAnotherEmail() {
    saveSentCode(undefined);
    setSent(undefined);
    setCode("");
    setFailure("");
    setNews("");
  }

  return (
    <form onSubmit={submit}>
      {sent ? (
        <>
          <label className="field">
            <span className="sent-to">Enter the 6 digits we sent to {sent.email}</span>
            <span className="code-slip">
              <input
                key={sent.id}
                className="code"
                name="code"
                inputMode="numeric"
                autoComplete="one-time-code"
                autoFocus={justSent}
                required
                pattern="[0-9]{6}"
                title="The 6 digits from the email"
                value={code}
                // Not a maximum length, because that would cut off a pasted "123 456".
                onChange={(e) => setCode(e.target.value.replace(/\D/g, "").slice(0, 6))}
              />
            </span>
          </label>
          {MAILBOX && <p>This copy sends no real emails. <a href={MAILBOX} target="_blank" rel="noreferrer">Open its mailbox</a></p>}
        </>
      ) : (
        <>
          <label className="field">
            Your email
            <input
              type="email"
              name="email"
              autoComplete="email"
              required
              maxLength={254}
              value={email}
              onChange={(e) => setEmail(e.target.value)}
            />
          </label>
          <p>{why}</p>
        </>
      )}
      {failure && <p className="card-error" role="alert">{failure}</p>}
      {news && <p className="sign-in-news" role="status">{news}</p>}
      <button type="submit" className="action" disabled={disabled}>
        {disabled ? "One moment…" : sent ? action : "Email me a code"}
      </button>
      {sent && (
        <p className="sign-in-other">
          <button type="button" className="link" disabled={disabled} onClick={() => send(true)}>Send a new code</button>
          <button type="button" className="link" disabled={disabled} onClick={useAnotherEmail}>Use another email</button>
        </p>
      )}
    </form>
  );
}
