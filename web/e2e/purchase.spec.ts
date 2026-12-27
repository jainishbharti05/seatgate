import { expect, test, type Page } from "@playwright/test";
import { deleteEvents, newEvent } from "./database";

test.afterEach(deleteEvents);

// Payments go to fakepay, so these prove that the page, nginx, the api, the
// worker and the webhooks work together. Stripe's own form is tried by hand
// after `make up-stripe`.

async function holdTwoSeats(page: Page, eventId: string) {
  await page.goto(`/events/${eventId}`);
  await page.getByRole("button", { name: "Seat 1", exact: true }).click();
  await page.getByRole("button", { name: "Seat 2", exact: true }).click();
  await page.getByLabel("Your email").fill(`${crypto.randomUUID()}@example.com`);
  await page.getByRole("button", { name: "Hold 2 seats" }).click();
}

const payButton = (page: Page) => page.getByRole("button", { name: "Pay $100.00" });
const booked = (page: Page) => page.getByRole("heading", { name: "Booked. See you there!" });
// Without a webhook, the worker asks after 15 seconds and then every 30.
const soon = { timeout: 25_000 };

test("a declined card, then a good one, and the seats are booked", async ({ page, browser }) => {
  const eventId = newEvent(300);
  await holdTwoSeats(page, eventId);
  await page.getByRole("button", { name: "Go to payment" }).click();
  await expect(page.getByRole("timer")).toHaveText(/^(10:00|9:5\d)$/); // extended

  await page.getByLabel("A card that is declined").check();
  await payButton(page).click();
  await expect(page.getByRole("alert")).toHaveText("Your card was declined.");
  await page.getByLabel("A card that works").check();
  await payButton(page).click();
  await expect(booked(page)).toBeVisible(soon);
  await expect(page.getByText("2 seats paid.")).toBeVisible();

  await page.reload();
  await expect(booked(page)).toBeVisible();
  const other = await (await browser.newContext()).newPage();
  await other.goto(`/events/${eventId}`);
  await expect(other.getByRole("button", { name: "Seat 1, taken" })).toBeDisabled();

  await page.getByRole("button", { name: "Buy more seats" }).click();
  await page.getByRole("button", { name: "Seat 3", exact: true }).click();
  await page.getByRole("button", { name: "Hold 1 seat" }).click();
  await expect(page.getByRole("heading", { name: "1 seat held for you" })).toBeVisible();
});

test("a reload while paying shows the card form again", async ({ page }) => {
  await holdTwoSeats(page, newEvent(300));
  await page.getByRole("button", { name: "Go to payment" }).click();
  await expect(payButton(page)).toBeVisible();
  await page.reload();
  await payButton(page).click();
  await expect(booked(page)).toBeVisible(soon);
});

test("seats can still be released on the payment page", async ({ page }) => {
  await holdTwoSeats(page, newEvent(300));
  await page.getByRole("button", { name: "Go to payment" }).click();
  await expect(payButton(page)).toBeVisible();
  await page.getByRole("button", { name: "Release seats" }).click();
  await expect(page.getByRole("status")).toHaveText("Seats released.");
  await expect(page.getByRole("button", { name: "Seat 1", exact: true })).toBeEnabled();
});

test("when the time to pay runs out, the shopper is told that nothing was charged", async ({ page }) => {
  await holdTwoSeats(page, newEvent(300, 3));
  await page.getByRole("button", { name: "Go to payment" }).click();
  await expect(page.getByRole("status")).toContainText("You have not been charged.", { timeout: 15_000 });
  await expect(page.getByRole("button", { name: "Seat 1", exact: true })).toBeEnabled();
});
