import { expect, test, type Browser, type Page } from "@playwright/test";
import { deleteEvents, newEvent, setRate } from "./database";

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
  const second = await askForSeat(browser, eventId, 2);
  await expect(inLine(second, 2)).toBeVisible();
  await expect(second.getByText("Nobody is being let in right now.")).toBeVisible();

  setRate(eventId, 6000);
  await expect(held(first)).toBeVisible(nextPoll);
  await expect(held(second)).toBeVisible(nextPoll);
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
  await expect(inLine(second, 1)).toBeVisible(nextPoll);
});
