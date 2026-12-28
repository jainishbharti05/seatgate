import { expect, test, type Page } from "@playwright/test";
import { deleteEvents, fillQueue, newEvent, removeLater, sellSeat, takeSeat } from "./database";
import { parseMoney } from "../src/format";

test.afterEach(deleteEvents);

/** Signs in with the local password from deploy/compose.yaml. */
async function signIn(page: Page, password = "seatgate") {
  await page.getByLabel("Username").fill("admin");
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
}

const number = (page: Page, name: string) => page.getByRole("group", { name, exact: true }).getByRole("definition");
const waiting = async (page: Page) => Number((await number(page, "In line").textContent())!.replace(",", ""));

test("an admin creates an event, and a faster rate shortens the line within 5 seconds", async ({ page }) => {
  test.setTimeout(60_000);
  await page.goto("/admin");
  await signIn(page, "wrong");
  await expect(page.getByRole("alert")).toHaveText("That username or password is wrong.");
  await signIn(page);

  await page.getByLabel("Event name").fill("Admin test");
  await page.getByLabel("Venue", { exact: true }).fill(`Small Hall ${crypto.randomUUID()}`);
  await page.getByLabel("City").fill("Pune");
  await page.getByLabel("People let in per minute").fill("60");
  const floor = page.getByRole("group", { name: "Section 1" });
  await floor.getByLabel("Name").fill("Floor");
  await floor.getByLabel("Price").fill("120.50");
  await floor.getByLabel("Rows").fill("2");
  await floor.getByLabel("Seats per row").fill("4");
  await page.getByRole("button", { name: "Add a section" }).click();
  const balcony = page.getByRole("group", { name: "Section 2" });
  await balcony.getByLabel("Name").fill("Balcony");
  await balcony.getByLabel("Price").fill("45");
  await balcony.getByLabel("Rows").fill("1");
  await balcony.getByLabel("Seats per row").fill("3");
  await expect(page.getByText("11 seats")).toBeVisible();
  await page.getByRole("button", { name: "Create event" }).click();

  await expect(page).toHaveURL(/\/admin\/events\/[0-9a-f-]{36}$/);
  const eventId = page.url().split("/").at(-1)!;
  removeLater(eventId);
  await expect(page.getByRole("heading", { name: "Admin test" })).toBeVisible();
  await expect(number(page, "Available")).toHaveText("11");
  await expect(number(page, "In line")).toHaveText("0");

  // One person a second, and then twenty.
  fillQueue(eventId, 500);
  await expect(number(page, "In line")).not.toHaveText("0");
  const before = await waiting(page);
  await page.waitForTimeout(4000);
  const slowly = before - (await waiting(page));
  expect(slowly).toBeGreaterThanOrEqual(2);
  expect(slowly).toBeLessThanOrEqual(7);

  const start = await waiting(page);
  await page.getByLabel("New rate").fill("1200");
  await page.getByRole("button", { name: "Change rate" }).click();
  await expect.poll(async () => start - (await waiting(page)), { timeout: 5000, intervals: [100] }).toBeGreaterThan(30);
  await expect(number(page, "Let in per minute")).toHaveText("1,200");

  // Shoppers see the event like any other.
  await page.getByRole("link", { name: "Seat map" }).click();
  await expect(page.getByRole("heading", { name: "Floor $120.50" })).toBeVisible();
  await expect(page.getByRole("button", { name: /^Seat / })).toHaveCount(11);
});

test("the numbers follow what is held and sold", async ({ page }) => {
  const eventId = newEvent(300);
  await page.goto(`/admin/events/${eventId}`);
  await signIn(page);
  await expect(number(page, "Available")).toHaveText("10");
  takeSeat(eventId, 1);
  sellSeat(eventId, 2);
  await expect(number(page, "Held")).toHaveText("1");
  await expect(number(page, "Sold")).toHaveText("1");
  await expect(number(page, "Available")).toHaveText("8");
  await expect(number(page, "Revenue")).toHaveText("$50.00");

  await page.reload();
  await expect(number(page, "Sold")).toHaveText("1"); // still signed in
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByLabel("Password")).toBeVisible();
  await page.reload();
  await expect(page.getByLabel("Password")).toBeVisible();
});

test("an event is created once, even if the first answer is lost", async ({ page }) => {
  await page.goto("/admin");
  await signIn(page);
  const name = `Once ${crypto.randomUUID()}`;
  await page.getByLabel("Event name").fill(name);
  await page.getByLabel("Venue", { exact: true }).fill(`Hall ${crypto.randomUUID()}`);
  await page.getByLabel("City").fill("Pune");
  let sent = 0;
  await page.route("**/api/admin/events", async (route) => {
    sent++;
    if (sent > 1) return route.continue();
    await route.fetch(); // the server does it, and the browser never hears of it
    await route.abort();
  });
  await page.getByRole("button", { name: "Create event" }).click();
  await expect(page).toHaveURL(/\/admin\/events\//);
  removeLater(page.url().split("/").at(-1)!);
  expect(sent).toBe(2);
  await page.goto("/admin");
  await expect(page.getByRole("link", { name })).toHaveCount(1);
});

test("the form keeps what was typed when the server refuses it", async ({ page }) => {
  await page.goto("/admin");
  await signIn(page);
  await page.getByLabel("Event name").fill("Wrong order");
  await page.getByLabel("Venue", { exact: true }).fill(`Hall ${crypto.randomUUID()}`);
  await page.getByLabel("City").fill("Pune");
  await page.getByLabel("Event starts").fill("2030-01-01T20:00");
  await page.getByLabel("Sale starts").fill("2030-01-01T21:00");
  await page.getByRole("button", { name: "Create event" }).click();
  await expect(page.getByRole("alert")).toHaveText("The sale has to start before the event.");
  await expect(page.getByLabel("Event name")).toHaveValue("Wrong order");
});

test("prices become cents without rounding", () => {
  expect(["45", "120.50", "0.5", "1.15", "$1,200.00", " 8.03 "].map(parseMoney)).toEqual([4500, 12050, 50, 115, 120000, 803]);
  expect(["", "a", "1.234", "-5", "1e3", ".", "1,50"].map(parseMoney)).toEqual(Array(7).fill(undefined));
});
