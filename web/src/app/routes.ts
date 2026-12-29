// Which page belongs to an address. Nine pages don't need a router library:
// nginx serves the same file for every path, and each link loads a new page.

type PageWithId = "title" | "event" | "order" | "adminEvent" | "gate";
type PageWithoutId = "home" | "orders" | "admin" | "newEvent";

// One member for each page, so that a check of the page tells TypeScript the rest.
export type Route =
  | { [P in PageWithoutId]: { page: P } }[PageWithoutId]
  | { [P in PageWithId]: { page: P; id: string } }[PageWithId];

const PATTERNS: [Route["page"], RegExp][] = [
  ["title", /^\/titles\/([^/]+)$/],
  ["event", /^\/events\/([^/]+)$/],
  ["orders", /^\/orders$/],
  ["order", /^\/orders\/([^/]+)$/],
  ["admin", /^\/admin$/],
  ["newEvent", /^\/admin\/new$/],
  ["adminEvent", /^\/admin\/events\/([^/]+)$/],
  ["gate", /^\/admin\/events\/([^/]+)\/gate$/],
];

/** Which page belongs to a path. Anything unknown is the home page. */
export function matchRoute(pathname: string): Route {
  const path = pathname.replace(/\/$/, "");
  for (const [page, pattern] of PATTERNS) {
    const match = pattern.exec(path);
    if (match) return { page, id: match[1] } as Route;
  }
  return { page: "home" };
}
