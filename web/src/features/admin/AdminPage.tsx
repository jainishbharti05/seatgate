import { useCallback, useEffect, useState } from "react";
import { adminApi } from "../../api/admin";
import type { Route } from "../../app/routes";
import { Bar } from "../../components/Bar";
import { paths } from "../../lib/paths";
import { usePageTitle } from "../../lib/usePageTitle";
import { AdminEventPage } from "./AdminEventPage";
import { AdminEventsPage } from "./AdminEventsPage";
import { isSignedOut, messageOf, type Explain } from "./explain";
import { GatePage } from "./gate/GatePage";
import { SignIn } from "./SignIn";

export type AdminRoute = Extract<Route, { page: "admin" | "adminEvent" | "gate" }>;

/** The frame of all admin pages. It shows them only to someone who is signed in. */
export default function AdminPage({ route }: { route: AdminRoute }) {
  const [signedIn, setSignedIn] = useState<boolean>();
  const [failure, setFailure] = useState("");
  usePageTitle("Admin");

  const explain: Explain = useCallback((error) => {
    if (isSignedOut(error)) setSignedIn(false);
    return messageOf(error);
  }, []);

  useEffect(() => {
    adminApi.checkSession().then(
      () => setSignedIn(true),
      (error) => (isSignedOut(error) ? setSignedIn(false) : setFailure(messageOf(error))),
    );
  }, []);

  function signOut() {
    adminApi.signOut().then(() => setSignedIn(false), (error) => setFailure(explain(error)));
  }

  function onSignedIn() {
    setFailure("");
    setSignedIn(true);
  }

  return (
    <>
      <Bar name="SeatGate admin" home={paths.admin}>
        {signedIn && <p className="account"><button type="button" className="link" onClick={signOut}>Sign out</button></p>}
      </Bar>
      <main className="page admin">
        {failure && <p role="alert">{failure}</p>}
        {signedIn === false && <SignIn onSignedIn={onSignedIn} />}
        {signedIn && <SignedInPage route={route} explain={explain} />}
      </main>
    </>
  );
}

function SignedInPage({ route, explain }: { route: AdminRoute; explain: Explain }) {
  switch (route.page) {
    case "admin":
      return <AdminEventsPage explain={explain} />;
    case "adminEvent":
      return <AdminEventPage eventId={route.id} explain={explain} />;
    case "gate":
      return <GatePage eventId={route.id} explain={explain} />;
  }
}
