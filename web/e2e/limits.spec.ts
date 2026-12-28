import { expect, test, type Page, type Route } from "@playwright/test";
import { deleteEvents, newEvent } from "./database";

test.afterEach(deleteEvents);

// The answers of a busy server are made up here, because the browser is what is
// tested. `make load-limits` tests the server.
const refuse = (route: Route, seconds: number) =>
  route.fulfill({
    status: 429,
    headers: { "Retry-After": String(seconds) },
    json: { error: { code: "rate_limited", message: "Too fast.", request_id: "req_test" } },
  });

async function chooseSeat(page: Page, eventId: string) {
  await page.goto(`/events/${eventId}`);
  await page.getByRole("button", { name: "Seat 1", exact: true }).click();
  await page.getByLabel("Your email").fill(`${crypto.randomUUID()}@example.com`);
}

const hold = (page: Page) => page.getByRole("button", { name: "Hold 1 seat" });
const held = (page: Page) => page.getByRole("heading", { name: "1 seat held for you" });

test("after a 429 the page waits as long as it was told and gets the seat", async ({ page }) => {
  await chooseSeat(page, newEvent(300));
  const tries: { at: number; key?: string }[] = [];
  await page.route("**/holds", (route) => {
    tries.push({ at: Date.now(), key: route.request().headers()["idempotency-key"] });
    return tries.length <= 2 ? refuse(route, 1) : route.continue();
  });
  await hold(page).click();
  await expect(held(page)).toBeVisible({ timeout: 10_000 });
  expect(tries).toHaveLength(3);
  expect(tries[1]!.at - tries[0]!.at).toBeGreaterThanOrEqual(1000);
  expect(tries[2]!.at - tries[1]!.at).toBeGreaterThanOrEqual(1000);
  expect(new Set(tries.map((t) => t.key)).size).toBe(1);
});

test("a long wait is not hidden, and the visitor can try again", async ({ page }) => {
  await chooseSeat(page, newEvent(300));
  await page.route("**/holds", (route) => refuse(route, 60));
  await hold(page).click();
  await expect(page.getByRole("status")).toHaveText("Too fast.");
  await page.unroute("**/holds");
  await hold(page).click();
  await expect(held(page)).toBeVisible();
});

test("the page doesn't forget a hold because of a 429", async ({ page }) => {
  await chooseSeat(page, newEvent(300));
  await hold(page).click();
  await expect(held(page)).toBeVisible();

  await page.route("**/api/holds/*", (route) => refuse(route, 60));
  const refused = page.waitForResponse((r) => r.status() === 429);
  await page.reload();
  await refused;
  await expect(page.getByRole("heading", { name: "Choose your seats" })).toBeVisible();
  await page.unroute("**/api/holds/*");
  await page.reload();
  await expect(held(page)).toBeVisible();
});

test("the waiting page keeps the place when it asked too often", async ({ page }) => {
  await chooseSeat(page, newEvent(300, 600, 0));
  await hold(page).click();
  const inLine = page.getByRole("heading", { name: "You are number 1 in line" });
  await expect(inLine).toBeVisible();
  // First a wait that is too long for one request, then a short one.
  const waits = [30, 1];
  await page.clock.install();
  await page.route("**/queue", (route) => {
    const seconds = waits.shift();
    return seconds ? refuse(route, seconds) : route.continue();
  });
  await page.reload();
  await expect(page.getByText("The waiting room isn't answering. Trying again…")).toBeVisible();
  await page.clock.runFor(29_000);
  expect(waits).toHaveLength(1);
  await page.clock.runFor(5_000);
  await expect.poll(() => waits.length).toBe(0);
  await page.clock.runFor(5_000);
  await expect(inLine).toBeVisible();
});

test("a seat map that keeps being refused asks less and less often", async ({ page }) => {
  const eventId = newEvent(300);
  await page.addInitScript(() => { Math.random = () => 0; }); // the shortest waits
  await page.clock.install();
  let asked = 0;
  await page.route("**/seats/stream", (route) => (asked++, refuse(route, 1)));
  await page.goto(`/events/${eventId}`);
  await expect.poll(() => asked).toBe(1);
  // After 0.5, 1, 2 and 4 seconds.
  for (const [i, ms] of [500, 1000, 2000, 4000].entries()) {
    await page.clock.runFor(ms * 0.6);
    expect(asked).toBe(i + 1);
    await page.clock.runFor(ms * 0.5);
    await expect.poll(() => asked).toBe(i + 2);
  }
});
