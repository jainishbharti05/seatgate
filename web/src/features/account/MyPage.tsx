import type { ReactNode } from "react";
import { Header } from "../../components/Header";
import { paths } from "../../lib/paths";
import { Account } from "./Account";
import styles from "./MyPage.module.css";
import { SignInForm } from "./SignInForm";
import type { useMine } from "./useMine";

/** A page for people who are signed in. Everyone else signs in on it first. */
export function MyPage({ mine, title, why, action, missing, children }: {
  mine: ReturnType<typeof useMine<unknown>>;
  title: string;
  why: string;
  action: string;
  missing?: string;
  children: ReactNode;
}) {
  const { user, problem, message, reload, signOut } = mine;
  return (
    <>
      <Header>
        {user && <Account user={user} onSignOut={signOut} />}
      </Header>
      <main className="page">
        {problem && <h1 className={styles.title}>{title}</h1>}
        {problem === "signed out" && (
          <div className={`panel ${styles.signIn}`}>
            <SignInForm why={why} action={action} busy={false} onSignedIn={reload} />
          </div>
        )}
        {problem === "missing" && <p className="prose" role="alert">{missing} <a href={paths.orders}>See your tickets</a></p>}
        {problem === "no answer" && (
          <p className="prose" role="alert">
            {message ?? "The server didn't answer."} <button type="button" className="link" onClick={reload}>Try again</button>
          </p>
        )}
        {children}
      </main>
    </>
  );
}
