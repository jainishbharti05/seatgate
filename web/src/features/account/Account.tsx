import type { User } from "../../api/types";
import styles from "./Account.module.css";

/** Who is signed in, for the top of a page. */
export function Account({ user, onSignOut }: { user: User; onSignOut: () => void }) {
  return (
    <p className={styles.account}>
      <span>{user.email}</span> <button type="button" className="link" onClick={onSignOut}>Sign out</button>
    </p>
  );
}
