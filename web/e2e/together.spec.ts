import { expect, test, type Page } from "@playwright/test";
import { holdTwoSeats } from "./buy";
import { addBalcony, deleteEvents, newEvent, openSaleIn, sellFirstSeats, takeSeat } from "./database";
import { signIn } from "./signIn";

test.afterEach(deleteEvents);

/** The numbers of the seats that are chosen or held, in order. */
const chosen = (page: Page) =>
  page.getByRole("main").getByRole("button", { pressed: true }).evaluateAll((seats) => seats.map((seat) => Number(seat.textContent)));

const sideBySide = (seats: number[]) => seats.every((n, i) => n === seats[0]! + i);

const more = (page: Page) => page.getByRole("button", { name: "One seat more" });
const fewer = (page: Page) => page.getByRole("button", { name: "One seat fewer" });

async function find(page: Page, count: number) {
  const now = async () => Number((await page.getByRole("button", { name: /^Find \d/ }).textContent())!.match(/\d+/));
  while ((await now()) < count) await more(page).click();
  while ((await now()) > count) await fewer(page).click();
  await page.getByRole("button", { name: count === 1 ? "Find 1 seat" : `Find ${count} seats` }).click();
}

test("the visitor says how many and gets seats side by side", async ({ page }) => {
  const eventId = newEvent(300);
  takeSeat(eventId, 5);
  await page.goto(`/events/${eventId}`);
  await find(page, 6);
  await expect(page.getByRole("status")).toHaveText("No row has 6 free seats side by side. Try fewer, or pick them on the map.");

  await find(page, 3);
  await expect(page.getByRole("heading", { name: "3 seats chosen" })).toBeFocused();
  const first = await chosen(page);
  expect(first).toHaveLength(3);
  expect(first).not.toContain(5);
  expect(sideBySide(first)).toBe(true);
  await expect(page.getByText(`Row A, seats ${first[0]} to ${first[2]}`)).toBeVisible();

  // The row has two places for three people.
  await page.getByRole("button", { name: "Find others" }).click();
  await expect.poll(() => chosen(page)).not.toEqual(first);
  const second = await chosen(page);
  expect(second).toHaveLength(3);
  expect(sideBySide(second)).toBe(true);

  await signIn(page);
  await page.getByRole("button", { name: "Hold 3 seats" }).click();
  await expect(page.getByRole("heading", { name: "3 seats held for you" })).toBeVisible();
  expect(await chosen(page)).toEqual(second);
});

test("one section at a time, and choosing again from the start", async ({ page }) => {
  const eventId = newEvent(300);
  addBalcony(eventId);
  await page.goto(`/events/${eventId}`);
  await page.getByLabel("Where").selectOption({ label: "Balcony, $30" });
  await find(page, 4);
  await expect(page.getByRole("status")).toContainText("No row in Balcony has 4 free seats side by side.");
  await find(page, 3);
  await expect(page.getByText("Balcony, 3 × $30.00")).toBeVisible();
  await page.getByRole("button", { name: "Find others" }).click();
  await expect(page.getByRole("status")).toHaveText("These are the only ones side by side.");

  await page.getByRole("button", { name: "Start again" }).click();
  await expect(page.getByRole("heading", { name: "Choose your seats" })).toBeVisible();
  await expect(page.getByLabel("Where")).toHaveValue(/\d+/); // still the same wish
  expect(await chosen(page)).toEqual([]);
});

test("someone who waits on the page can choose once the sale opens", async ({ page }) => {
  const eventId = newEvent(300);
  openSaleIn(eventId, 4);
  await page.goto(`/events/${eventId}`);
  await expect(page.getByText("The sale opens")).toBeVisible();
  await expect(page.getByRole("button", { name: "Find 2 seats" })).toBeVisible({ timeout: 10_000 });
});

test("the summary has everything that will be paid for", async ({ page, request }) => {
  const eventId = newEvent(300);
  const event = await (await request.get(`/api/events/${eventId}`)).json();
  const email = await holdTwoSeats(page, eventId);
  const summary = page.getByRole("region", { name: "Your order" });
  await expect(summary).toContainText(event.name);
  await expect(summary).toContainText(`${event.venue}, Mumbai`);
  await expect(summary).toContainText("Row A, seats 1 and 2");
  await expect(summary).toContainText("Floor, 2 × $50.00");
  await expect(summary).toContainText("Total$100.00");
  await expect(summary).toContainText(email);
  await page.getByRole("button", { name: "Go to payment" }).click();
  await expect(page.getByRole("button", { name: "Pay $100.00" })).toBeVisible();
  await expect(summary).toBeVisible();
});

test("nobody gets more than ten seats for one show", async ({ page }) => {
  const eventId = newEvent(300, 600, 6000, 16);
  await page.goto(`/events/${eventId}`);
  // Signs in with 3 seats, while the account already has 8.
  for (const n of [11, 12, 13]) await page.getByRole("button", { name: `Seat ${n}`, exact: true }).click();
  const email = await signIn(page);
  await page.route("**/api/session", async (route) => {
    const answer = await route.fetch();
    if (route.request().method() === "POST") sellFirstSeats(eventId, 8, email);
    await route.fulfill({ response: answer });
  });
  await page.getByRole("button", { name: "Hold 3 seats" }).click();
  await expect(page.getByRole("status")).toHaveText("You already have 8 seats for this show, and one person can have 10. Keep 2 of these at most.");

  await page.getByRole("button", { name: "Seat 13", exact: true }).click();
  await expect(page.getByText("With the 8 you have, that is the most for one person.")).toBeVisible();
  await page.getByRole("button", { name: "Hold 2 seats" }).click();
  await expect(page.getByRole("heading", { name: "2 seats held for you" })).toBeVisible();
  await page.getByRole("button", { name: "Release seats" }).click();

  // The page knows it from the start now.
  await page.reload();
  await expect(page.getByText("You have 8 seats for this show, so you can pick up to 2 more on the map.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Find 2 seats" })).toBeVisible();
  await expect(more(page)).toBeDisabled();
});

test("someone with ten seats is told so and finds their tickets", async ({ page }) => {
  const eventId = newEvent(300, 600, 6000, 12);
  await page.goto(`/events/${eventId}`);
  await page.getByRole("button", { name: "Seat 11", exact: true }).click();
  const email = await signIn(page);
  await page.getByRole("button", { name: "Hold 1 seat" }).click();
  await page.getByRole("button", { name: "Release seats" }).click();
  sellFirstSeats(eventId, 10, email);
  await page.reload();
  await expect(page.getByRole("heading", { name: "You have 10 seats for this show" })).toBeVisible();
  await page.getByRole("button", { name: "Seat 11", exact: true }).click();
  expect(await chosen(page)).toEqual([]);
  await page.getByRole("link", { name: "See your tickets" }).click();
  await expect(page).toHaveURL(/\/orders$/);
});
