import type { User } from "../../api/types";

/** Who is signed in, for the top of a page. */
export function Account({ user, onSignOut }: { user: User; onSignOut: () => void }) {
  return (
    <p className="account">
      {user.email} <button type="button" className="link" onClick={onSignOut}>Sign out</button>
    </p>
  );
}
