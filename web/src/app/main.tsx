import "@fontsource-variable/familjen-grotesk/wght.css";
import "../styles.css";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import { matchRoute } from "./routes";

// If a bank sends the shopper back here, Stripe adds the payment's secret to
// the address. The page doesn't need it, and it shouldn't be shared or saved.
if (new URLSearchParams(location.search).has("payment_intent_client_secret")) {
  history.replaceState(null, "", location.pathname);
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App route={matchRoute(location.pathname)} />
  </StrictMode>,
);
