import { expect, test } from "@playwright/test";
import { addShowtime, deleteEvents, newEvent, sellSeat, startAtNoon } from "./database";

test.afterEach(deleteEvents);

test("one title shows all its venues and times, and each time has its own seats", async ({ page, request }) => {
  const eventId = newEvent(60);
  startAtNoon(eventId); // so that three hours later is still the same day
  addShowtime(eventId, 3);
  const otherVenue = `Annex ${crypto.randomUUID()}`;
  addShowtime(eventId, 5, otherVenue);
  const event = await (await request.get(`/api/events/${eventId}`)).json();

  const stub = page.getByRole("link", { name: event.name });
  // The list can be 10 seconds old, and so can miss the showtimes added last.
  await expect(async () => {
    await page.goto("/");
    await expect(stub).toContainText("2 showtimes", { timeout: 1000 });
  }).toPass({ timeout: 20_000 });
  await expect(stub).toContainText("from $50");
  await stub.click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText(event.name);
  const first = page.getByRole("region", { name: `${event.venue}, Mumbai` });
  const times = first.getByRole("listitem").getByRole("link");
  const other = page.getByRole("region", { name: `${otherVenue}, Delhi` });
  await expect(times).toHaveCount(2);
  await expect(other).toHaveCount(0);
  await page.getByRole("button", { name: "Delhi" }).click();
  await expect(other.getByRole("listitem").getByRole("link")).toHaveCount(1);
  await expect(first).toHaveCount(0);
  await page.getByRole("button", { name: "Mumbai" }).click();

  await times.first().click();
  await expect(page).toHaveURL(`/events/${eventId}`);
  await expect(page.getByRole("button", { name: /^Seat \d+/ })).toHaveCount(10);
  await page.getByRole("link", { name: "Other times" }).click();
  await expect(first).toBeVisible();
});

test("a wrong link to a title says so", async ({ page }) => {
  await page.goto(`/titles/${crypto.randomUUID()}`);
  await expect(page.getByRole("alert")).toContainText("no such title");
});

test("a showtime says when it is filling up", async ({ page, request }) => {
  const eventId = newEvent(60);
  for (let seat = 1; seat <= 5; seat++) sellSeat(eventId, seat);
  const event = await (await request.get(`/api/events/${eventId}`)).json();
  await expect(async () => {
    await page.goto(`/titles/${event.title_id}`);
    await expect(page.getByText("Filling fast")).toBeVisible({ timeout: 1000 });
  }).toPass({ timeout: 20_000 });
});
