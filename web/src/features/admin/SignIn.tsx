import { useState, type FormEvent } from "react";
import { adminApi } from "../../api/admin";
import { Picture } from "../../pictures/Picture";
import { messageOf } from "./explain";
import styles from "./SignIn.module.css";

const OUR_PICTURE = { artwork: "seat", category: "theatre", poster_url: "" } as const;

/** Admins have a name and a password, not a code by email. */
export function SignIn({ onSignedIn }: { onSignedIn: () => void }) {
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    setBusy(true);
    setFailure("");
    try {
      await adminApi.signIn(String(form.get("username")), String(form.get("password")));
      onSignedIn();
    } catch (error) {
      setFailure(messageOf(error));
      setBusy(false);
    }
  }

  return (
    <div className={styles.page}>
      <form className={`panel ${styles.form}`} onSubmit={submit}>
        <h1>Sign in</h1>
        <label className="field">Username<input name="username" autoComplete="username" required /></label>
        <label className="field">Password<input name="password" type="password" autoComplete="current-password" required /></label>
        <button type="submit" className="button" disabled={busy}>Sign in</button>
        {failure && <p className="error" role="alert">{failure}</p>}
      </form>
      <Picture of={OUR_PICTURE} className={styles.picture} seatSize={14.5} entrance lively />
    </div>
  );
}
