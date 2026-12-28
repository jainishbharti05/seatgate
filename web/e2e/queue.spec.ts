import { expect, test, type Browser, type Page } from "@playwright/test";
import { deleteEvents, newEvent, setRate, takeSeat } from "./database";

test.afterEach(deleteEvents);

/** Opens the event in a new browser profile and asks for one seat. */
async function askForSeat(browser: Browser, eventId: string, seat: number): Promise<Page> {
  const page = await (await browser.newContext()).newPage();
  await page.goto(`/events/${eventId}`);
  await page.getByRole("button", { name: `Seat ${seat}`, exact: true }).click();
  await page.getByLabel("Your email").fill(`${crypto.randomUUID()}@example.com`);
  await page.getByRole("button", { name: "Hold 1 seat" }).click();
  return page;
}

const inLine = (page: Page, n: number) => page.getByRole("heading", { name: `You are number ${n} in line` });
const held = (page: Page) => page.getByRole("heading", { name: "1 seat held for you" });
// While nobody is let in, the page asks every 15 to 18 seconds.
const nextPoll = { timeout: 25_000 };

test("people wait in line and get their seats when it's their turn", async ({ browser }) => {
  test.setTimeout(60_000);
  const eventId = newEvent(300, 600, 0);
  const first = await askForSeat(browser, eventId, 1);
  await expect(inLine(first, 1)).toBeVisible();
  await expect(first).toHaveURL(`/events/${eventId}/wait`);
  const second = await askForSeat(browser, eventId, 2);
  await expect(inLine(second, 2)).toBeVisible();
  await expect(second.getByText("Nobody is being let in right now.")).toBeVisible();

  setRate(eventId, 6000);
  await expect(held(first)).toBeVisible(nextPoll);
  await expect(held(second)).toBeVisible(nextPoll);
  await expect(second).toHaveURL(`/events/${eventId}`);
});

test("someone who leaves the line can choose again, and the next one moves up", async ({ browser }) => {
  test.setTimeout(60_000);
  const eventId = newEvent(300, 600, 0);
  const first = await askForSeat(browser, eventId, 1);
  await expect(inLine(first, 1)).toBeVisible();
  const second = await askForSeat(browser, eventId, 2);
  await expect(inLine(second, 2)).toBeVisible();

  await first.getByRole("button", { name: "Leave the line" }).click();
  await expect(first.getByRole("button", { name: "Hold 1 seat" })).toBeEnabled();
  await expect(held(first)).toHaveCount(0);
  await expect(inLine(second, 1)).toBeVisible(nextPoll);
});

test("the waiting page asks only for the place in line, and a reload keeps it", async ({ browser }) => {
  const page = await askForSeat(browser, newEvent(300, 600, 0), 1);
  await expect(inLine(page, 1)).toBeVisible();
  const requests: string[] = [];
  page.on("request", (r) => {
    if (r.url().includes("/api/")) requests.push(`${r.method()} ${r.url().split("/").at(-1)}`);
  });
  await page.reload();
  await expect(inLine(page, 1)).toBeVisible();
  expect(requests).toEqual(["GET queue"]);
});

test("a seat that is gone when the wait is over", async ({ browser }) => {
  test.setTimeout(60_000);
  const eventId = newEvent(300, 600, 0);
  const waiting = await askForSeat(browser, eventId, 1);
  await expect(inLine(waiting, 1)).toBeVisible();
  // Someone who was let in earlier takes the seat.
  takeSeat(eventId, 1);
  setRate(eventId, 6000);
  await expect(waiting.getByRole("status")).toHaveText("It's your turn. The seats you had chosen are gone, so pick others.", nextPoll);
  await waiting.getByRole("button", { name: "Seat 2", exact: true }).click();
  await waiting.getByRole("button", { name: "Hold 1 seat" }).click();
  await expect(held(waiting)).toBeVisible();
});

test("the waiting page opens and says so when the api doesn't answer", async ({ browser }) => {
  const page = await askForSeat(browser, newEvent(300, 600, 0), 1);
  await expect(inLine(page, 1)).toBeVisible();
  await page.route("**/api/**", (route) => route.abort());
  await page.reload();
  await expect(page.getByText("The waiting room isn't answering. Trying again…")).toBeVisible({ timeout: 10_000 });
  await page.unroute("**/api/**");
  await expect(inLine(page, 1)).toBeVisible({ timeout: 10_000 });
});

test("someone who opens the waiting page without signing in is sent to the event", async ({ page }) => {
  const eventId = newEvent(300);
  await page.goto(`/events/${eventId}/wait`);
  await expect(page).toHaveURL(`/events/${eventId}`);
  await expect(page.getByRole("heading", { name: "Choose your seats" })).toBeVisible();
});
