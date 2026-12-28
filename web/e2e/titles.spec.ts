import { expect, test } from "@playwright/test";
import { addShowtime, deleteEvents, newEvent } from "./database";

test.afterEach(deleteEvents);

test("one title shows all its venues and times, and each time has its own seats", async ({ page, request }) => {
  const eventId = newEvent(60);
  addShowtime(eventId, 3);
  const otherVenue = `Annex ${crypto.randomUUID()}`;
  addShowtime(eventId, 5, otherVenue);
  const event = await (await request.get(`/api/events/${eventId}`)).json();

  await page.goto("/");
  await page.getByRole("link", { name: event.name }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText(event.name);
  const first = page.getByRole("region", { name: `${event.venue}, Mumbai` });
  await expect(first.getByRole("link")).toHaveCount(2);
  await expect(page.getByRole("region", { name: `${otherVenue}, Delhi` }).getByRole("link")).toHaveCount(1);

  await first.getByRole("link").first().click();
  await expect(page).toHaveURL(`/events/${eventId}`);
  await expect(page.getByRole("button", { name: /^Seat \d+/ })).toHaveCount(10);
  await page.getByRole("link", { name: "Other times" }).click();
  await expect(first).toBeVisible();
});

test("a wrong link to a title says so", async ({ page }) => {
  await page.goto(`/titles/${crypto.randomUUID()}`);
  await expect(page.getByRole("alert")).toContainText("no such title");
});
