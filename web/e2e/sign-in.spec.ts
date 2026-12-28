import { expect, test, type Page } from "@playwright/test";
import { deleteEvents, expireCodes, newEvent } from "./database";
import { askForCode, codeField, codeFor, codesFor, newEmail } from "./signIn";

test.afterEach(deleteEvents);

async function chooseSeat(page: Page, eventId: string) {
  await page.goto(`/events/${eventId}`);
  await page.getByRole("button", { name: "Seat 1", exact: true }).click();
}

const hold = (page: Page) => page.getByRole("button", { name: "Hold 1 seat" });
const held = (page: Page) => page.getByRole("heading", { name: "1 seat held for you" });

test("a wrong code is refused, and then the right one holds the seat", async ({ page }) => {
  await chooseSeat(page, newEvent(300));
  const email = await askForCode(page);
  const code = await codeFor(page, email);
  await codeField(page).fill(code === "123456" ? "654321" : "123456");
  await hold(page).click();
  await expect(page.getByRole("alert")).toContainText("That code is wrong.");

  await codeField(page).fill(`${code.slice(0, 3)} ${code.slice(3)}`); // as some people paste it
  await hold(page).click();
  await expect(held(page)).toBeVisible();
  await expect(page.getByRole("banner")).toContainText(email);
});

test("an old code is refused, and a new one works", async ({ page }) => {
  await chooseSeat(page, newEvent(300));
  const email = await askForCode(page);
  const old = await codeFor(page, email);
  expireCodes(email);
  await codeField(page).fill(old);
  await hold(page).click();
  await expect(page.getByRole("alert")).toHaveText("This code no longer works. Send a new one.");

  await page.getByRole("button", { name: "Send a new code" }).click();
  await expect(page.getByText("A new code is on its way.")).toBeVisible();
  await codeField(page).fill(await codeFor(page, email, 2));
  await hold(page).click();
  await expect(held(page)).toBeVisible();
});

test("after a reload the code from the email still works", async ({ page }) => {
  await chooseSeat(page, newEvent(300));
  const email = await askForCode(page);
  await page.reload();
  await page.getByRole("button", { name: "Seat 1", exact: true }).click();
  await codeField(page).fill(await codeFor(page, email));
  await hold(page).click();
  await expect(held(page)).toBeVisible();
});

test("a typo in the address can be corrected", async ({ page }) => {
  await chooseSeat(page, newEvent(300));
  const typo = await askForCode(page);
  await page.getByRole("button", { name: "Use another email" }).click();
  await expect(page.getByLabel("Your email")).toHaveValue(typo);
  const email = await askForCode(page, newEmail());
  await codeField(page).fill(await codeFor(page, email));
  await hold(page).click();
  await expect(held(page)).toBeVisible();
});

test("a lost answer doesn't send a second email", async ({ page }) => {
  await chooseSeat(page, newEvent(300));
  let asked = 0;
  await page.route("**/session/code", async (route) => {
    if (asked++ > 0) return route.continue();
    await route.fetch(); // the server sends the code
    await route.abort(); // and the browser never hears about it
  });
  const email = await askForCode(page);
  await codeField(page).fill(await codeFor(page, email));
  await hold(page).click();
  await expect(held(page)).toBeVisible();
  expect(asked).toBe(2);
  expect(await codesFor(page, email)).toHaveLength(1);
});

test("the place for the code fits on the screen and shows all six digits", async ({ page }) => {
  await chooseSeat(page, newEvent(300));
  await askForCode(page, `${"long-".repeat(12)}${newEmail()}`);
  await codeField(page).fill("888888");
  const [code, slip] = await codeField(page).evaluate((input: HTMLInputElement) =>
    [[input.scrollWidth, input.clientWidth], [input.parentElement!.scrollWidth, input.parentElement!.clientWidth]]);
  expect(code![0]).toBeLessThanOrEqual(code![1]!);
  expect(slip![0]).toBeLessThanOrEqual(slip![1]!);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
});
