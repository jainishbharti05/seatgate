import { lazy, Suspense } from "react";
import { BrokenPage } from "../components/BrokenPage";
import { ErrorBoundary } from "../components/ErrorBoundary";
import { EventPage } from "../features/booking/EventPage";
import { HomePage } from "../features/browse/HomePage";
import { OrderPage } from "../features/orders/OrderPage";
import { OrdersPage } from "../features/orders/OrdersPage";
import { TitlePage } from "../features/title/TitlePage";
import type { Route } from "./routes";

// Shoppers don't load the code of the admin pages.
const AdminPage = lazy(() => import("../features/admin/AdminPage"));

export function App({ route }: { route: Route }) {
  return (
    <ErrorBoundary fallback={<BrokenPage />}>
      <Suspense>
        <Page route={route} />
      </Suspense>
    </ErrorBoundary>
  );
}

function Page({ route }: { route: Route }) {
  switch (route.page) {
    case "home":
      return <HomePage />;
    case "title":
      return <TitlePage titleId={route.id} />;
    case "event":
      return <EventPage eventId={route.id} />;
    case "orders":
      return <OrdersPage />;
    case "order":
      return <OrderPage orderId={route.id} />;
    case "admin":
    case "newEvent":
    case "adminEvent":
    case "gate":
      return <AdminPage route={route} />;
  }
}
