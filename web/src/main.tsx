import "@fontsource-variable/archivo/standard.css";
import "./styles.css";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { EventList } from "./EventList";
import { EventPage } from "./EventPage";

// Two pages don't need a router library. nginx serves this app for every path.
const eventId = location.pathname.match(/^\/events\/([^/]+)\/?$/)?.[1];

createRoot(document.getElementById("root")!).render(
  <StrictMode>{eventId ? <EventPage eventId={eventId} /> : <EventList />}</StrictMode>,
);
