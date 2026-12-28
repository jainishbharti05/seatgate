import { expect, test, type Browser, type Page } from "@playwright/test";
import { deleteEvents, newEvent } from "./database";
import { signIn } from "./signIn";

test.afterEach(deleteEvents);

/** Opens the event in a separate browser profile, with its own cookies. */
async function open(browser: Browser, eventId: string, prepare?: (page: Page) => Promise<unknown>): Promise<Page> {
  const page = await (await browser.newContext()).newPage();
  await prepare?.(page);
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
  if (await page.getByLabel("Your email").isVisible()) await signIn(page);
  await page.getByRole("button", { name: /^Hold \d seat/ }).click();
}

test("a seat held in one browser is refused in the other until the timer ends", async ({ browser }) => {
  const eventId = newEvent(8);
  // The second browser doesn't hear about changes, so it still shows the seat
  // as free and really asks the server for it.
  const [first, second] = await Promise.all([
    open(browser, eventId),
    open(browser, eventId, (page) => page.route("**/seats/stream", (route) => route.abort())),
  ]);
  await holdSeats(first, 4, 5);
  await expect(heldByMe(first, 4)).toBeVisible();
  await expect(first.getByRole("timer")).toHaveText(/^0:0\d$/);
  await holdSeats(second, 4);
  await expect(second.getByRole("status")).toContainText("just taken");
  await expect(heldByMe(second, 4)).toHaveCount(0);

  await second.unroute("**/seats/stream");
  await expect(taken(second, 4)).toBeVisible();
  await expect(taken(second, 4)).toBeDisabled();

  // Nobody touches the first browser. Its hold ends by itself.
  await expect(first.getByRole("status")).toContainText("Your time ran out", { timeout: 15_000 });
  await expect(seat(second, 4)).toBeEnabled();
  await holdSeats(second, 4);
  await expect(heldByMe(second, 4)).toBeVisible();
  await expect(taken(first, 4)).toBeVisible();
});

/** Calls back in the page at the moment that the seat is shown as taken. */
const takenAt = (page: Page, n: number) =>
  page.evaluate((label) => new Promise<number>((resolve) => {
    const look = () => document.querySelector(`[aria-label="${label}"]`) ? resolve(Date.now()) : requestAnimationFrame(look);
    look();
  }), `Seat ${n}, taken`);

test("a second browser sees a held seat within half a second", async ({ browser }) => {
  const eventId = newEvent(300);
  const [first, second] = await Promise.all([open(browser, eventId), open(browser, eventId)]);
  await holdSeats(first, 1); // signs in, and warms everything up
  await expect(taken(second, 1)).toBeVisible();
  await first.getByRole("button", { name: "Release seats" }).click();
  await expect(seat(first, 2)).toBeEnabled();

  await seat(first, 2).click();
  const seen = takenAt(second, 2);
  const answered = first.waitForResponse((r) => r.url().endsWith("/holds") && r.status() === 201);
  await first.getByRole("button", { name: "Hold 1 seat" }).click();
  const { startTime, responseStart } = (await answered).request().timing();
  const delay = (await seen) - (startTime + responseStart);
  console.log(`seen after ${Math.round(delay)} ms`);
  expect(delay).toBeLessThan(500);
});

test("the seat map connects again after a lost connection", async ({ browser }) => {
  const eventId = newEvent(300);
  let refused = 0;
  const [first, second] = await Promise.all([
    open(browser, eventId),
    open(browser, eventId, (page) =>
      // A complete answer that isn't a stream, as from nginx without an api.
      page.route("**/seats/stream", (route) => (++refused <= 2 ? route.fulfill({ status: 502 }) : route.continue()))),
  ]);
  await holdSeats(first, 6);
  await expect(taken(second, 6)).toBeVisible({ timeout: 10_000 });
  expect(refused).toBe(3);
});

test("a hold survives a reload, and releasing it frees the seats for others", async ({ browser }) => {
  const eventId = newEvent(300);
  const [first, second] = await Promise.all([open(browser, eventId), open(browser, eventId)]);
  await holdSeats(first, 1, 2);
  await expect(first.getByRole("heading", { name: "2 seats held for you" })).toBeVisible();
  await expect(first.getByRole("region", { name: "Your order" })).toContainText("Total$100.00");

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

test("seats that show as held before the answer arrives are not called taken", async ({ browser }) => {
  const eventId = newEvent(300);
  const [page, other] = await Promise.all([open(browser, eventId), open(browser, eventId)]);
  await page.route("**/holds", async (route) => {
    const answer = await route.fetch();
    await expect(taken(other, 3)).toBeVisible(); // the live map is faster than the answer
    await page.waitForTimeout(500);
    await route.fulfill({ response: answer });
  });
  await holdSeats(page, 3);
  await expect(heldByMe(page, 3)).toBeVisible();
  await expect(page.getByRole("status")).toHaveText("");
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

test("a small laptop window shows whole rows of seats", async ({ page, isMobile }) => {
  test.skip(isMobile, "on a phone the map scrolls sideways, so that the seats are large enough for a finger");
  await page.setViewportSize({ width: 1024, height: 700 });
  await page.goto(`/events/${newEvent(60, 600, 6000, 20)}`);
  await expect(seat(page, 1)).toBeInViewport({ ratio: 1 });
  await expect(seat(page, 20)).toBeInViewport({ ratio: 1 });
});
