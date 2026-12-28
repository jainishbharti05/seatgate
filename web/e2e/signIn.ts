import { expect, type Page } from "@playwright/test";

// The mail server that `make up` starts.
const MAILBOX = "http://localhost:8025";

export const newEmail = () => `${crypto.randomUUID()}@example.com`;

/** Every email that was sent to this address, newest first. */
export async function mailTo(page: Page, email: string): Promise<{ ID: string; Subject: string }[]> {
  const found = await page.request.get(`${MAILBOX}/api/v1/search`, { params: { query: `to:"${email}"` } });
  return ((await found.json()) as { messages: { ID: string; Subject: string }[] }).messages;
}

/** The codes that were sent to this address, newest first. */
export async function codesFor(page: Page, email: string): Promise<string[]> {
  const subjects = (await mailTo(page, email)).map((m) => m.Subject);
  return subjects.filter((s) => s.endsWith("is your SeatGate code")).map((s) => s.slice(0, 6));
}

/** Waits until this many codes have arrived and returns the newest. */
export async function codeFor(page: Page, email: string, nth = 1): Promise<string> {
  await expect.poll(async () => (await codesFor(page, email)).length, { timeout: 10_000 }).toBe(nth);
  return (await codesFor(page, email))[0]!;
}

export const codeField = (page: Page) => page.getByLabel("Enter the 6 digits we sent to");

export async function askForCode(page: Page, email = newEmail()): Promise<string> {
  await page.getByLabel("Your email").fill(email);
  await page.getByRole("button", { name: "Email me a code" }).click();
  await expect(codeField(page)).toBeFocused();
  return email;
}

/** Fills in an email and its code. The button after it signs in and holds the seats. */
export async function signIn(page: Page): Promise<string> {
  const email = await askForCode(page);
  await codeField(page).fill(await codeFor(page, email));
  return email;
}
