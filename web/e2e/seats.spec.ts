import { execFileSync } from "node:child_process";
import { expect, test, type Browser, type Page } from "@playwright/test";

function sql(statement: string): string {
  return execFileSync(
    "docker",
    ["compose", "-f", "../deploy/compose.yaml", "exec", "-T", "postgres",
      "psql", "-U", "seatgate", "-d", "seatgate", "-v", "ON_ERROR_STOP=1", "-qtA", "-c", statement],
    { encoding: "utf8" },
  ).trim();
}

const events: string[] = [];

/** Creates an event with one row of ten seats and returns its id. */
function newEvent(holdSeconds: number): string {
  const eventId = sql(`
    WITH event AS (
      INSERT INTO events (name, venue, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute, hold_seconds)
      VALUES ('Browser test', 'Hall', now() + interval '1 day', now(), now(), 100, ${holdSeconds}) RETURNING id
    ), section AS (
      INSERT INTO sections (event_id, name, price_cents, position)
      SELECT id, 'Floor', 5000, 1 FROM event RETURNING id, event_id
    ), new_seats AS (
      INSERT INTO seats (event_id, section_id, row_label, seat_number)
      SELECT event_id, id, 'A', n FROM section, generate_series(1, 10) n
    )
    SELECT id FROM event`);
  events.push(eventId);
  return eventId;
}

// These events are in the local development database, so don't leave them there.
test.afterEach(() => {
  for (const id of events.splice(0)) {
    sql(`
      DELETE FROM seat_claims WHERE hold_id IN (SELECT id FROM holds WHERE event_id = '${id}');
      DELETE FROM holds WHERE event_id = '${id}';
      DELETE FROM seats WHERE event_id = '${id}';
      DELETE FROM sections WHERE event_id = '${id}';
      DELETE FROM events WHERE id = '${id}'`);
  }
});

/** Opens the event in a separate browser profile, with its own cookies. */
async function open(browser: Browser, eventId: string): Promise<Page> {
  const page = await (await browser.newContext()).newPage();
  await page.goto(`/events/${eventId}`);
  await expect(seat(page, 1)).toBeVisible();
  return page;
}

// The name of a seat goes on with ", taken" or ", held by you".
const seat = (page: Page, n: number) => page.getByRole("button", { name: new RegExp(`^Seat ${n}(,|$)`) });
const heldByMe = (page: Page, n: number) => page.getByRole("button", { name: `Seat ${n}, held by you` });
const taken = (page: Page, n: number) => page.getByRole("button", { name: `Seat ${n}, taken` });

async function holdSeats(page: Page, ...seats: number[]) {
  for (const n of seats) await seat(page, n).click();
  const email = page.getByLabel("Your email");
  if (await email.isVisible()) await email.fill(`${crypto.randomUUID()}@example.com`);
  await page.getByRole("button", { name: /^Hold \d seat/ }).click();
}

test("a seat held in one browser is refused in the other until the timer ends", async ({ browser }) => {
  const eventId = newEvent(8);
  const [first, second] = await Promise.all([open(browser, eventId), open(browser, eventId)]);

  // The second browser stops hearing about changes, so it still shows the
  // seat as free and really asks the server for it.
  await second.route("**/seats", (route) => route.abort());
  await holdSeats(first, 4, 5);
  await expect(heldByMe(first, 4)).toBeVisible();
  await expect(first.getByRole("timer")).toHaveText(/^0:0\d$/);
  await holdSeats(second, 4);
  await expect(second.getByRole("status")).toContainText("just taken");
  await expect(heldByMe(second, 4)).toHaveCount(0);

  await second.unroute("**/seats");
  await expect(taken(second, 4)).toBeVisible();
  await expect(taken(second, 4)).toBeDisabled();

  // Nobody touches the first browser. Its hold ends by itself.
  await expect(first.getByRole("status")).toContainText("Your time ran out", { timeout: 15_000 });
  await expect(seat(second, 4)).toBeEnabled();
  await holdSeats(second, 4);
  await expect(heldByMe(second, 4)).toBeVisible();
  await expect(taken(first, 4)).toBeVisible();
});

test("a hold survives a reload, and releasing it frees the seats for others", async ({ browser }) => {
  const eventId = newEvent(300);
  const [first, second] = await Promise.all([open(browser, eventId), open(browser, eventId)]);
  await holdSeats(first, 1, 2);
  await expect(first.getByRole("heading", { name: "2 seats held for you" })).toBeVisible();
  await expect(first.getByText("$100.00")).toBeVisible();

  await first.reload();
  await expect(heldByMe(first, 2)).toBeVisible();
  await expect(first.getByRole("timer")).toHaveText(/^4:\d\d$/);
  await expect(taken(second, 1)).toBeVisible();

  await first.getByRole("button", { name: "Release seats" }).click();
  await expect(first.getByRole("status")).toHaveText("Seats released.");
  await expect(seat(second, 1)).toBeEnabled();
});

test("a lost answer doesn't cost the visitor their seats", async ({ browser }) => {
  const page = await open(browser, newEvent(300));
  const keys: (string | undefined)[] = [];
  await page.route("**/holds", async (route) => {
    keys.push(route.request().headers()["idempotency-key"]);
    if (keys.length > 1) return route.continue();
    await route.fetch(); // the server creates the hold
    await route.abort(); // and the browser never hears about it
  });
  const replayed = page.waitForResponse((r) => r.url().endsWith("/holds") && r.headers()["idempotency-replayed"] === "true");

  await holdSeats(page, 7);
  await replayed;
  await expect(heldByMe(page, 7)).toBeVisible();
  expect(keys).toHaveLength(2);
  expect(keys[0]).toBeTruthy();
  expect(keys[1]).toBe(keys[0]);
});

test("a second tab shows the same hold", async ({ browser }) => {
  const eventId = newEvent(300);
  const first = await open(browser, eventId);
  const second = await first.context().newPage();
  await second.goto(`/events/${eventId}`);
  await expect(seat(second, 3)).toBeVisible();

  await holdSeats(first, 3);
  await expect(heldByMe(second, 3)).toBeVisible();
  await second.getByRole("button", { name: "Release seats" }).click();
  await expect(first.getByRole("heading", { name: "Choose your seats" })).toBeVisible();
});

test("a chosen seat that someone else takes is no longer chosen", async ({ browser }) => {
  const eventId = newEvent(300);
  const [first, second] = await Promise.all([open(browser, eventId), open(browser, eventId)]);
  await seat(second, 8).click();
  await seat(second, 9).click();
  await holdSeats(first, 8);
  await expect(second.getByRole("status")).toContainText("Someone else just took 1 seat");
  await expect(second.getByRole("heading", { name: "1 seat chosen" })).toBeVisible();
});

test("no more seats than one person may hold", async ({ browser }) => {
  const page = await open(browser, newEvent(300));
  for (let n = 1; n <= 7; n++) await seat(page, n).click();
  await expect(page.getByRole("heading", { name: "6 seats chosen" })).toBeVisible();
});
