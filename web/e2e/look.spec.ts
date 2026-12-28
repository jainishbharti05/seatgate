import { expect, test, type Page } from "@playwright/test";
import { deleteEvents, newEvent } from "./database";

test.afterEach(deleteEvents);

const WHITE = "rgb(255, 255, 255)";
const DARK = "rgb(23, 22, 26)";
const background = (page: Page) => expect(page.locator("html"));

test("the page follows the computer until the visitor picks a mode, on every page", async ({ page, request }) => {
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto("/admin");
  await background(page).toHaveCSS("background-color", DARK);
  await page.emulateMedia({ colorScheme: "light" });
  await background(page).toHaveCSS("background-color", WHITE);

  await page.getByRole("button", { name: "Switch to dark mode" }).click();
  await background(page).toHaveCSS("background-color", DARK);
  await expect(page.locator('meta[name="theme-color"]')).toHaveAttribute("content", "#17161a");
  await expect(page.getByRole("button", { name: "Switch to light mode" })).toBeVisible();

  const eventId = newEvent(60);
  const event = await (await request.get(`/api/events/${eventId}`)).json();
  // Without an answer, the waiting page stays instead of asking for the email.
  await page.route("**/queue", (route) => route.abort());
  for (const path of ["/", `/titles/${event.title_id}`, `/events/${eventId}`, `/events/${eventId}/wait`, "/orders"]) {
    await page.goto(path);
    await expect(page.getByRole("button", { name: "Switch to light mode" })).toBeVisible();
    await background(page).toHaveCSS("background-color", DARK);
  }
  await page.getByRole("button", { name: "Switch to light mode" }).click();
  await background(page).toHaveCSS("background-color", WHITE);
  await page.goto("/");
  await background(page).toHaveCSS("background-color", WHITE);
});

test("no page is wider than the screen", async ({ page, request }) => {
  const eventId = newEvent(60);
  const event = await (await request.get(`/api/events/${eventId}`)).json();
  await page.route("**/queue", (route) => route.abort());
  for (const path of ["/", "/?soon=1", `/titles/${event.title_id}`, `/events/${eventId}`, `/events/${eventId}/wait`, "/orders", "/admin"]) {
    await page.goto(path);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), path).toBeLessThanOrEqual(0);
  }
});
