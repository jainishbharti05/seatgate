import { expect, test, type Page } from "@playwright/test";
import { booked, buyTwoSeats, holdTwoSeats, payButton, soon } from "./buy";
import { deleteEvents, newEvent, openSaleIn } from "./database";

test.afterEach(deleteEvents);

/** Collects what the browser refused because of the Content-Security-Policy. */
function watchRefusals(page: Page): string[] {
  const refused: string[] = [];
  page.on("console", (message) => {
    if (message.text().includes("Content Security Policy")) refused.push(message.text());
  });
  return refused;
}

test("every answer has the headers that protect visitors, and each only once", async ({ request }) => {
  const paths = ["/", "/theme.js", "/events/some-event/wait", "/api/titles", "/api/no-such-thing"];
  for (const path of paths) {
    const answer = await request.get(path);
    const values = (name: string) => answer.headersArray().filter((h) => h.name.toLowerCase() === name).map((h) => h.value);
    expect(values("content-security-policy"), path).toHaveLength(1);
    expect(values("content-security-policy")[0], path).toContain("frame-ancestors 'none'");
    expect(values("x-content-type-options"), path).toEqual(["nosniff"]);
    expect(values("referrer-policy"), path).toHaveLength(1);
    expect(values("cache-control"), path).toEqual([path.startsWith("/api/") ? "no-store" : "no-cache"]);
    expect(values("server"), path).toEqual(["nginx"]);
  }
});

test("our own pages do nothing that the browser refuses", async ({ page }) => {
  const refused = watchRefusals(page);
  await page.goto("/");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await buyTwoSeats(page, newEvent(300));
  await page.getByRole("link", { name: "Show your tickets" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

  const later = newEvent(300);
  openSaleIn(later, 600);
  await page.goto(`/events/${later}/wait`);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  expect(refused).toEqual([]);
});

test("a script that someone put into a page does not run", async ({ page }) => {
  const refused = watchRefusals(page);
  await page.goto("/");
  await page.evaluate(() => {
    const script = document.createElement("script");
    script.textContent = "document.title = 'broken into'";
    document.body.append(script);
  });
  await expect(page).not.toHaveTitle("broken into");
  expect(refused).toHaveLength(1);
});

test("without the code of the card form, the seats stay held and a reload helps", async ({ page }) => {
  await page.route("**/assets/PracticeForm-*.js", (route) => route.abort());
  await holdTwoSeats(page, newEvent(300));
  await page.getByRole("button", { name: "Go to payment" }).click();
  await expect(page.getByRole("alert")).toContainText("The card form could not be loaded.");
  await expect(page.getByRole("heading", { name: "2 seats held for you" })).toBeVisible();

  await page.unroute("**/assets/PracticeForm-*.js");
  await page.reload();
  await payButton(page).click();
  await expect(booked(page)).toBeVisible(soon);
});

test("a page that can't be drawn says so and offers to reload", async ({ page }) => {
  await page.route("**/assets/AdminPage-*.js", (route) => route.abort());
  await page.goto("/admin");
  await expect(page.getByRole("heading", { name: "This page stopped working" })).toBeVisible();
  await page.unroute("**/assets/AdminPage-*.js");
  await page.getByRole("button", { name: "Reload the page" }).click();
  await expect(page.getByLabel("Password")).toBeVisible();
});
