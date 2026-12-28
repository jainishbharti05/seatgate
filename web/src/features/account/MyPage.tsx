import type { ReactNode } from "react";
import { Bar } from "../../components/Bar";
import { paths } from "../../lib/paths";
import { Account } from "./Account";
import { SignInForm } from "./SignInForm";
import type { useMine } from "./useMine";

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
        {user && <Account user={user} onSignOut={signOut} />}
      </Bar>
      <main className={`page ${paper}`}>
        {problem && <h1>{title}</h1>}
        {problem === "signed out" && (
          <div className="sign-in">
            <SignInForm why={why} action={action} busy={false} onSignedIn={reload} />
          </div>
        )}
        {problem === "missing" && <p className="lead" role="alert">{missing} <a href={paths.orders}>See your orders</a></p>}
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
