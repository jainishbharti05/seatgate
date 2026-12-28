import "@fontsource-variable/archivo/standard.css";
import "./styles.css";
import { lazy, StrictMode, Suspense } from "react";
import { createRoot } from "react-dom/client";
import { EventList } from "./EventList";
import { EventPage } from "./EventPage";

// Shoppers don't load the code of the admin pages.
const AdminPage = lazy(() => import("./AdminPage"));

// Four pages don't need a router library. nginx serves this app for every path.
const eventId = location.pathname.match(/^\/events\/([^/]+)\/?$/)?.[1];
const admin = location.pathname.match(/^\/admin(?:\/events\/([^/]+))?\/?$/);

// If a bank sends the shopper back here, Stripe adds the payment's secret to
// the address. The page doesn't need it, and it shouldn't be shared or saved.
if (new URLSearchParams(location.search).has("payment_intent_client_secret")) {
  history.replaceState(null, "", location.pathname);
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    {admin ? (
      <Suspense>
        <AdminPage eventId={admin[1]} />
      </Suspense>
    ) : eventId ? (
      <EventPage eventId={eventId} />
    ) : (
      <EventList />
    )}
  </StrictMode>,
);
