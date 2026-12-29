/** The addresses of our pages, for links. app/routes.ts reads them. */
export const paths = {
  home: "/",
  title: (titleId: string) => `/titles/${titleId}`,
  event: (eventId: string) => `/events/${eventId}`,
  /** Not a page of this app but of wait.html, which works without React. */
  waiting: (eventId: string) => `/events/${eventId}/wait`,
  orders: "/orders",
  order: (orderId: string) => `/orders/${orderId}`,
  admin: "/admin",
  newEvent: "/admin/new",
  adminEvent: (eventId: string) => `/admin/events/${eventId}`,
  gate: (eventId: string) => `/admin/events/${eventId}/gate`,
};
