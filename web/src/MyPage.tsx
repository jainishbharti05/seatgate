import { useCallback, useEffect, useState, type ReactNode } from "react";
import { api, ApiError, isTooMany, isUnanswered, type User } from "./api";
import { Bar } from "./Bar";
import { SignInForm } from "./SignInForm";

type Mine<T> = {
  data?: T;
  user?: User;
  /** What stands in the way of the data. */
  problem?: "signed out" | "missing" | "no answer";
  /** What the server says about the problem, if that helps. */
  message?: string;
};

/** Loads something that belongs to whoever is signed in. Keep `load` the same between renders. */
export function useMine<T>(load: () => Promise<T>) {
  const [state, setState] = useState<Mine<T>>({});

  const reload = useCallback(async () => {
    try {
      const [data, user] = await Promise.all([load(), api.getSession()]);
      setState({ data, user });
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) return setState({ problem: "signed out" });
      // What is already on the page is better than an error.
      if (isUnanswered(error)) {
        const message = isTooMany(error) ? error.message : undefined;
        return setState((before) => (before.data ? { ...before } : { problem: "no answer", message }));
      }
      const user = await api.getSession().catch(() => undefined);
      setState({ problem: "missing", user });
    }
  }, [load]);
  useEffect(() => void reload(), [reload]);

  return { ...state, reload, signOut: () => api.signOut().then(() => setState({ problem: "signed out" }), () => {}) };
}

/** A page for people who are signed in. Everyone else signs in on it first. */
export function MyPage({ mine, title, why, action, missing, paper = "", children }: {
  mine: ReturnType<typeof useMine<unknown>>;
  title: string;
  why: string;
  action: string;
  missing?: string;
  paper?: string;
  children: ReactNode;
}) {
  const { user, problem, message, reload, signOut } = mine;
  return (
    <>
      <Bar>
        {user && (
          <p className="account">
            {user.email} <button type="button" className="link" onClick={signOut}>Sign out</button>
          </p>
        )}
      </Bar>
      <main className={`page ${paper}`}>
        {problem && <h1>{title}</h1>}
        {problem === "signed out" && (
          <div className="sign-in">
            <SignInForm why={why} action={action} busy={false} onSignedIn={reload} />
          </div>
        )}
        {problem === "missing" && <p className="lead" role="alert">{missing} <a href="/orders">See your orders</a></p>}
        {problem === "no answer" && (
          <p className="lead" role="alert">
            {message ?? "The server didn't answer."} <button type="button" className="link" onClick={reload}>Try again</button>
          </p>
        )}
        {children}
      </main>
    </>
  );
}
