import { expect, test, type Page } from "@playwright/test";
import { adminCookies, type Cookies } from "./adminSession";
import { addShowtime, deleteEvents, endYesterday, fillQueue, newEvent, removeLater, sellSeat, startAtNoon, takeSeat } from "./database";

let cookies: Cookies;
test.beforeAll(async ({ playwright, baseURL }) => {
  cookies = await adminCookies(playwright.request, baseURL);
});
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

  await page.getByRole("link", { name: "New event" }).click();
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
  await expect(page.getByText("$50, 1 of 10 sold")).toBeVisible();

  await page.getByRole("button", { name: "Let nobody in" }).click();
  await expect(page.getByText("Nobody is let in now.")).toBeVisible();
  await expect(number(page, "Let in per minute")).toHaveText("0");
  // The old rate is still in the field.
  await page.getByRole("button", { name: "Change rate" }).click();
  await expect(number(page, "Let in per minute")).toHaveText("6,000");

  await page.reload();
  await expect(number(page, "Sold")).toHaveText("1"); // still signed in
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByLabel("Password")).toBeVisible();
  await page.reload();
  await expect(page.getByLabel("Password")).toBeVisible();
});

test("an event is created once, even if the first answer is lost", async ({ page }) => {
  await page.context().addCookies(cookies);
  await page.goto("/admin/new");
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

test("the list has the times of a show together, finds it, and keeps what is over apart", async ({ page, request }) => {
  const eventId = newEvent(300);
  startAtNoon(eventId);
  addShowtime(eventId, 3, `Annex ${crypto.randomUUID()}`);
  const pastId = newEvent(300);
  endYesterday(pastId);
  const nameOf = async (id: string) => (await (await request.get(`/api/events/${id}`)).json()).name as string;
  const [name, past] = [await nameOf(eventId), await nameOf(pastId)];

  await page.context().addCookies(cookies);
  await page.goto("/admin");
  const show = page.getByRole("listitem").filter({ has: page.getByRole("heading", { name }) });
  await expect(show.getByRole("link")).toHaveText([/12:00.PM/, /3:00.PM.*Annex/]);
  await expect(page.getByRole("heading", { name: past })).toHaveCount(0);

  await page.getByLabel("Search events").fill(`${name} annex`);
  await expect(page.getByText("1 event.")).toBeVisible();
  await expect(show.getByRole("link")).toHaveCount(1);
  await page.getByLabel("Search events").fill(past);
  await expect(page.getByText("No event fits this search.")).toBeVisible();
  await page.getByRole("button", { name: "Over" }).click();
  await expect(page.getByRole("heading", { name: past })).toBeVisible();

  // Not only at the desk. Here because the phone project skips the admin tests.
  await page.setViewportSize({ width: 390, height: 800 });
  for (const path of ["/admin", "/admin/new", `/admin/events/${eventId}`]) {
    await page.goto(path);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), path).toBeLessThanOrEqual(0);
  }
});

test("another showtime of a known title asks only for what is new", async ({ page, request }) => {
  const eventId = newEvent(300);
  const { name, venue, city } = await (await request.get(`/api/events/${eventId}`)).json();
  await page.context().addCookies(cookies);
  await page.goto("/admin/new");
  await expect(page.getByLabel("Description")).toBeVisible();
  await page.getByLabel("Event name").fill(name.toUpperCase());
  await expect(page.getByText(`This adds a showtime to ${name}.`)).toBeVisible();
  await expect(page.getByLabel("Description")).toHaveCount(0);
  await page.getByLabel("Venue", { exact: true }).fill(venue);
  await expect(page.getByLabel("City")).toHaveValue(city);
  await expect(page.getByLabel("Address of the venue")).toHaveCount(0);
  await page.getByLabel("Category").selectOption("comedy"); // so it is another title
  await expect(page.getByLabel("Description")).toBeVisible();
});

test("the form keeps what was typed when the server refuses it", async ({ page }) => {
  await page.context().addCookies(cookies);
  await page.goto("/admin/new");
  await page.getByLabel("Event name").fill("Wrong order");
  await page.getByLabel("Venue", { exact: true }).fill(`Hall ${crypto.randomUUID()}`);
  await page.getByLabel("City").fill("Pune");
  await page.getByLabel("Event starts").fill("2030-01-01T20:00");
  await page.getByLabel("Sale starts").fill("2030-01-01T21:00");
  await page.getByRole("button", { name: "Create event" }).click();
  await expect(page.getByRole("alert")).toHaveText("The sale has to start before the event.");
  await expect(page.getByLabel("Event name")).toHaveValue("Wrong order");
});
