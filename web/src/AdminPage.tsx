import { useCallback, useEffect, useState, type FormEvent } from "react";
import { AdminEvent } from "./AdminEvent";
import { AdminEvents } from "./AdminEvents";
import { api, ApiError } from "./api";
import { Bar } from "./Bar";
import { Gate } from "./Gate";

const isSignedOut = (error: unknown) => error instanceof ApiError && error.status === 401;

export const messageOf = (error: unknown) =>
  error instanceof ApiError ? error.message : "The service is not answering. Try again in a moment.";

/** /admin has all events, /admin/events/{id} one of them, and /admin/events/{id}/gate scans its tickets. */
export default function AdminPage({ eventId, gate }: { eventId: string | undefined; gate: boolean }) {
  const [signedIn, setSignedIn] = useState<boolean>();
  const [failure, setFailure] = useState("");

  // Every admin page gives its errors to this. A session that has ended leads to
  // the sign-in form, and the rest is for the page to show.
  const explain = useCallback((error: unknown): string => {
    if (isSignedOut(error)) setSignedIn(false);
    return messageOf(error);
  }, []);

  useEffect(() => {
    document.title = "Admin | SeatGate";
    api.checkAdmin().then(
      () => setSignedIn(true),
      (error) => (isSignedOut(error) ? setSignedIn(false) : setFailure(messageOf(error))),
    );
  }, []);

  function signOut() {
    api.signOutAdmin().then(() => setSignedIn(false), (error) => setFailure(explain(error)));
  }

  return (
    <>
      <Bar name="SeatGate admin" home="/admin">
        {signedIn && <p className="account"><button type="button" className="link" onClick={signOut}>Sign out</button></p>}
      </Bar>
      <main className="page admin">
        {failure && <p role="alert">{failure}</p>}
        {signedIn === false && <SignIn onSignedIn={() => (setFailure(""), setSignedIn(true))} />}
        {signedIn && !eventId && <AdminEvents explain={explain} />}
        {signedIn && eventId && (gate ? <Gate eventId={eventId} explain={explain} /> : <AdminEvent eventId={eventId} explain={explain} />)}
      </main>
    </>
  );
}

function SignIn({ onSignedIn }: { onSignedIn: () => void }) {
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    setBusy(true);
    setFailure("");
    try {
      await api.signInAdmin(String(form.get("username")), String(form.get("password")));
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
