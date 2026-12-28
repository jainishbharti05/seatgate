import { useState, type FormEvent } from "react";
import { adminApi } from "../../api/admin";
import { messageOf } from "./explain";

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
    <form className="admin-sign-in" onSubmit={submit}>
      <h1>Sign in</h1>
      <label className="field">Username<input name="username" autoComplete="username" required /></label>
      <label className="field">Password<input name="password" type="password" autoComplete="current-password" required /></label>
      <button type="submit" className="action" disabled={busy}>Sign in</button>
      {failure && <p className="card-error" role="alert">{failure}</p>}
    </form>
  );
}
