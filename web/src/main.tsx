import "@fontsource-variable/familjen-grotesk/wght.css";
import "./styles.css";
import { lazy, StrictMode, Suspense } from "react";
import { createRoot } from "react-dom/client";
import { BrokenPage, ErrorBoundary } from "./ErrorBoundary";
import { EventPage } from "./EventPage";
import { HomePage } from "./HomePage";
import { OrderPage } from "./OrderPage";
import { OrdersPage } from "./OrdersPage";
import { TitlePage } from "./TitlePage";

// Shoppers don't load the code of the admin pages.
const AdminPage = lazy(() => import("./AdminPage"));

// Eight pages don't need a router library. nginx serves this app for every path.
const eventId = location.pathname.match(/^\/events\/([^/]+)\/?$/)?.[1];
const titleId = location.pathname.match(/^\/titles\/([^/]+)\/?$/)?.[1];
const orders = location.pathname.match(/^\/orders(?:\/([^/]+))?\/?$/);
const admin = location.pathname.match(/^\/admin(?:\/events\/([^/]+)(\/gate)?)?\/?$/);

// If a bank sends the shopper back here, Stripe adds the payment's secret to
// the address. The page doesn't need it, and it shouldn't be shared or saved.
if (new URLSearchParams(location.search).has("payment_intent_client_secret")) {
  history.replaceState(null, "", location.pathname);
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <ErrorBoundary fallback={<BrokenPage />}>
      {admin ? (
        <Suspense>
          <AdminPage eventId={admin[1]} gate={!!admin[2]} />
        </Suspense>
      ) : eventId ? (
        <EventPage eventId={eventId} />
      ) : titleId ? (
        <TitlePage titleId={titleId} />
      ) : orders?.[1] ? (
        <OrderPage orderId={orders[1]} />
      ) : orders ? (
        <OrdersPage />
      ) : (
        <HomePage />
      )}
    </ErrorBoundary>
  </StrictMode>,
);
