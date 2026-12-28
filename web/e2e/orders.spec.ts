import { expect, test, type Locator, type Page } from "@playwright/test";
import jsQR from "jsqr";
import { booked, buyTwoSeats, holdTwoSeats, payButton, soon } from "./buy";
import { deleteEvents, newEvent, startIn, useFirstTicket } from "./database";
import { askForCode, codeField, codeFor, mailTo } from "./signIn";

test.afterEach(deleteEvents);

/** What a scanner reads when it looks at this part of the screen. */
async function scan(page: Page, what: Locator): Promise<string | undefined> {
  const picture = (await what.screenshot({ scale: "css" })).toString("base64");
  const { url, width, height } = await page.evaluate(async (base64) => {
    const image = new Image();
    image.src = `data:image/png;base64,${base64}`;
    await image.decode();
    const context = new OffscreenCanvas(image.width, image.height).getContext("2d")!;
    context.drawImage(image, 0, 0);
    // As text, because a million separate numbers take seconds to hand over.
    const reader = new FileReader();
    reader.readAsDataURL(new Blob([context.getImageData(0, 0, image.width, image.height).data]));
    await new Promise((resolve) => (reader.onload = resolve));
    return { url: reader.result as string, width: image.width, height: image.height };
  }, picture);
  return jsQR(new Uint8ClampedArray(Buffer.from(url.split(",")[1]!, "base64")), width, height)?.data;
}

const tickets = (page: Page) => page.getByRole("article");

test("after closing the browser, someone signs in again and finds their tickets", async ({ page, browser }) => {
  const email = await buyTwoSeats(page, newEvent(300));
  await page.context().close();

  const later = await (await browser.newContext()).newPage();
  await later.goto("/orders");
  await askForCode(later, email);
  await codeField(later).fill(await codeFor(later, email, 2));
  await later.getByRole("button", { name: "Show my tickets" }).click();
  await later.getByRole("link", { name: "2 seats" }).click();

  await expect(tickets(later)).toHaveCount(2);
  await expect(tickets(later).nth(0)).toHaveAccessibleName("Ticket for Floor, Row A, seat 1");
  await expect(tickets(later).nth(1)).toHaveAccessibleName("Ticket for Floor, Row A, seat 2");
  const codes = new Set<string>();
  for (const colorScheme of ["light", "dark"] as const) {
    await later.emulateMedia({ colorScheme });
    for (const ticket of await tickets(later).all()) {
      const read = await scan(later, ticket);
      expect(read).toMatch(/^[0-9A-Z]{16}$/);
      await expect(ticket).toContainText(read!.match(/.{4}/g)!.join(" "));
      codes.add(read!);
    }
  }
  expect(codes.size).toBe(2);
  expect(await later.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);

  await later.getByRole("button", { name: "Sign out" }).click();
  await expect(later.getByLabel("Your email")).toBeVisible();
  await expect(tickets(later)).toHaveCount(0);
});

test("the email brings the tickets and leads to them, but only for the buyer", async ({ page, browser }) => {
  const email = await buyTwoSeats(page, newEvent(300));
  const isTickets = (m: { Subject: string }) => m.Subject.startsWith("Your tickets for Browser test");
  await expect.poll(async () => (await mailTo(page, email)).filter(isTickets).length, { timeout: 10_000 }).toBe(1);
  const { ID } = (await mailTo(page, email)).find(isTickets)!;
  const mail = await (await page.request.get(`http://localhost:8025/api/v1/message/${ID}`)).json();
  expect(mail.Inline).toHaveLength(2);
  const link = mail.HTML.match(/href="([^"]+\/orders\/[^"]+)"/)[1];

  await page.getByRole("link", { name: "Show your tickets" }).click();
  await expect(tickets(page)).toHaveCount(2);
  expect(page.url()).toBe(link);
  for (const ticket of await tickets(page).all()) expect(mail.Text).toContain(await ticket.getByText(/^\w{4}( \w{4}){3}$/).textContent());

  const other = await (await browser.newContext()).newPage();
  await other.goto(link);
  await expect(other.getByRole("heading", { name: "Your tickets" })).toBeVisible();
  const stranger = await askForCode(other);
  await codeField(other).fill(await codeFor(other, stranger));
  await other.getByRole("button", { name: "Show my tickets" }).click();
  await expect(other.getByRole("alert")).toContainText("This account has no such order.");
  await other.getByRole("link", { name: "See your tickets" }).click();
  await expect(other.getByText("Nothing booked with this email yet.")).toBeVisible();
});

test("orders are sorted by date, and say when something is over or was not paid", async ({ page, request }) => {
  const event = await (await request.get(`/api/events/${newEvent(300)}`)).json();
  const order = (name: string, days: number, status = "confirmed") => ({
    id: crypto.randomUUID(), status, total_cents: 5000, currency: "usd", created_at: new Date().toISOString(),
    event: { ...event, name, starts_at: new Date(Date.now() + days * 86_400_000).toISOString() },
    seats: [{ id: 1, section: "Floor", row: "A", number: 1 }],
  });
  const orders = [
    order("Long ago", -9), order("In a week", 7), order("Refused", 3, "capture_failed"),
    order("Just started", -0.05), order("Yesterday", -1), order("Paying", 1, "pending_capture"),
  ];
  await page.route("**/api/session", (route) => route.fulfill({ json: { id: crypto.randomUUID(), email: "a@example.com" } }));
  await page.route("**/api/bookings", (route) => route.fulfill({ json: { bookings: orders } }));
  await page.goto("/orders");
  await expect(page.getByRole("main").getByRole("listitem").getByRole("heading")).toHaveText(["Just started", "Paying", "Refused", "In a week", "Yesterday", "Long ago"]);
  await expect(page.getByRole("link", { name: "Refused" })).toContainText("Not paid, not booked");
  await expect(page.getByRole("link", { name: "Paying" })).toContainText("Confirming payment");

  // The tickets appear by themselves once the payment is confirmed.
  const paying = orders.at(-1)!;
  let asked = 0;
  await page.route(`**/api/bookings/${paying.id}`, (route) => {
    const done = ++asked > 2;
    const seats = paying.seats.map((s) => (done ? { ...s, ticket: { code: "0123456789ABCDEF", qr: ["10", "01"] } } : s));
    return route.fulfill({ json: { ...paying, status: done ? "confirmed" : "pending_capture", seats } });
  });
  await page.getByRole("link", { name: "Paying" }).click();
  await expect(page.getByRole("status")).toContainText("being confirmed");
  await expect(tickets(page)).toContainText("0123 4567 89AB CDEF", { timeout: 10_000 });
});

test("someone cancels an order, gets the money back, and someone else can have the seats", async ({ page, browser }) => {
  const eventId = newEvent(300);
  await holdTwoSeats(page, eventId);
  await expect(page.getByText("You can cancel the whole order until")).toBeVisible();
  await page.getByRole("button", { name: "Go to payment" }).click();
  await payButton(page).click();
  await expect(booked(page)).toBeVisible(soon);
  await page.getByRole("link", { name: "Show your tickets" }).click();

  const other = await (await browser.newContext()).newPage();
  await other.goto(`/events/${eventId}`);
  const seat = other.getByRole("button", { name: "Seat 1", exact: true });
  await expect(seat).toHaveCount(0);

  await page.getByRole("button", { name: "Cancel this order" }).click();
  await expect(page.getByRole("heading", { name: "Cancel all 2 seats?" })).toBeFocused();
  await page.getByRole("button", { name: "Keep my tickets" }).click();
  await expect(tickets(page)).toHaveCount(2);
  await page.getByRole("button", { name: "Cancel this order" }).click();
  await page.getByRole("button", { name: "Cancel the order" }).click();

  const cancelled = page.getByRole("article", { name: "Cancelled order" });
  await expect(cancelled).toContainText("Floor, row A, seats 1 and 2");
  await expect(cancelled).toContainText("Refunded$100.00", soon); // the page finds out by itself
  await expect(tickets(page)).toHaveCount(1);
  await expect(page.getByRole("img", { name: "QR code" })).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  await seat.click(); // on a page that was open all the time
  await page.getByRole("link", { name: "All your tickets" }).click();
  await expect(page.getByRole("link", { name: "2 seats" })).toContainText("Cancelled");
});

test("an order that can't be cancelled says why", async ({ page }) => {
  const eventId = newEvent(300);
  await buyTwoSeats(page, eventId);
  await page.getByRole("link", { name: "Show your tickets" }).click();
  await page.getByRole("button", { name: "Cancel this order" }).click();
  useFirstTicket(eventId); // while they think about it
  await page.getByRole("button", { name: "Cancel the order" }).click();
  await expect(page.getByRole("alert")).toContainText("A ticket from this order was already used");
  await expect(tickets(page)).toHaveCount(2);

  startIn(eventId, 23);
  await page.reload();
  await expect(page.getByText("This order could be cancelled until")).toBeVisible();
  await expect(page.getByRole("button", { name: "Cancel this order" })).toHaveCount(0);
});

test("a server that doesn't answer is not the end", async ({ page }) => {
  await page.route("**/api/session", (route) => route.fulfill({ json: { id: crypto.randomUUID(), email: "a@example.com" } }));
  await page.route("**/api/bookings", (route) => route.abort());
  await page.goto("/orders");
  await expect(page.getByRole("alert")).toContainText("The server didn't answer.", { timeout: 10_000 });
  await page.unroute("**/api/bookings");
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.getByLabel("Your email")).toBeVisible();
});
