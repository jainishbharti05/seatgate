import "@fontsource-variable/archivo/standard.css";
import "./styles.css";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { EventList } from "./EventList";
import { EventPage } from "./EventPage";

// Two pages don't need a router library. nginx serves this app for every path.
const eventId = location.pathname.match(/^\/events\/([^/]+)\/?$/)?.[1];

// If a bank sends the shopper back here, Stripe adds the payment's secret to
// the address. The page doesn't need it, and it shouldn't be shared or saved.
if (new URLSearchParams(location.search).has("payment_intent_client_secret")) {
  history.replaceState(null, "", location.pathname);
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>{eventId ? <EventPage eventId={eventId} /> : <EventList />}</StrictMode>,
);
