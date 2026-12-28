import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { buyTwoSeats, myTickets } from "./buy";
import { deleteEvents, newEvent } from "./database";

// Chromium plays this film instead of a real camera. It reads the file when a
// page starts the camera, so each test can write its own.
const film = join(mkdtempSync(join(tmpdir(), "seatgate-")), "camera.y4m");
test.use({
  launchOptions: {
    executablePath: process.env.CHROMIUM_PATH || undefined,
    args: ["--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream", `--use-file-for-fake-video-capture=${film}`],
  },
});

// One sign-in for all tests here, because the server allows 10 a minute.
let cookies: Parameters<BrowserContext["addCookies"]>[0];
test.beforeAll(async ({ playwright, baseURL }) => {
  const visitor = await playwright.request.newContext({ baseURL });
  const answer = await visitor.post("/api/admin/session", { data: { username: "admin", password: "seatgate" } });
  expect(answer.status()).toBe(204);
  cookies = (await visitor.storageState()).cookies;
  await visitor.dispose();
});
test.afterEach(deleteEvents);

const WIDTH = 320;
const HEIGHT = 240;
const FRAMES_PER_SECOND = 10;

/** Films scenes of QR codes, each for some seconds. Without a code there is only a grey wall. */
function shoot(...scenes: { qr?: string[]; seconds: number }[]) {
  const frames = scenes.flatMap(({ qr, seconds }) => {
    const light = Buffer.alloc(WIDTH * HEIGHT, 120);
    const square = 6;
    const edge = 4;
    const side = qr ? (qr.length + 2 * edge) * square : 0;
    for (let y = 0; y < side; y++) {
      for (let x = 0; x < side; x++) {
        const black = qr![Math.floor(y / square) - edge]?.[Math.floor(x / square) - edge] === "1";
        light[(y + 30) * WIDTH + x + 70] = black ? 30 : 220;
      }
    }
    const colour = Buffer.alloc((WIDTH * HEIGHT) / 2, 128); // none
    return Array<Buffer>(seconds * FRAMES_PER_SECOND).fill(Buffer.concat([Buffer.from("FRAME\n"), light, colour]));
  });
  writeFileSync(film, Buffer.concat([Buffer.from(`YUV4MPEG2 W${WIDTH} H${HEIGHT} F${FRAMES_PER_SECOND}:1 Ip A1:1 C420jpeg\n`), ...frames]));
}

async function openGate(page: Page, eventId: string) {
  await page.context().addCookies(cookies);
  await page.goto(`/admin/events/${eventId}`);
  await page.getByRole("link", { name: "Scan tickets at the entrance" }).click();
  await expect(page.getByText("Hold a ticket’s QR code in front of the camera")).toBeVisible();
}

const GREEN = "rgb(18, 113, 91)";
const RED = "rgb(179, 32, 58)";
const answer = (page: Page) => page.getByRole("status");
const verdict = (page: Page) => answer(page).getByRole("heading");

async function type(page: Page, code: string) {
  await page.getByLabel("Ticket code").fill(code);
  await page.getByRole("button", { name: "Check ticket" }).click();
}

test("the camera lets a ticket in once, and refuses it when it is shown again", async ({ page }) => {
  test.setTimeout(60_000);
  const eventId = newEvent(300);
  await buyTwoSeats(page, eventId);
  const [first] = await myTickets(page);
  // The film starts again at its end, so the ticket goes away and comes back.
  shoot({ qr: first!.qr, seconds: 3 }, { seconds: 3 });

  await openGate(page, eventId);
  let scans = 0;
  page.on("request", (r) => void (r.url().endsWith("/scans") && scans++));
  await page.getByRole("button", { name: "Start the camera" }).click();
  await expect(verdict(page)).toHaveText("Let in");
  await expect(answer(page)).toContainText("Floor, row A, seat 1");
  await expect(answer(page).locator("[data-past]")).toBeVisible(); // the ticket is gone
  expect(scans, "a ticket that stays in front of the camera is one scan").toBe(1);
  await expect(verdict(page)).toHaveText("Already used", { timeout: 10_000 });

  await page.getByRole("button", { name: "Stop the camera" }).click();
  await expect(page.getByRole("button", { name: "Start the camera" })).toBeVisible();
});

test("typed codes work, also carelessly, and every refusal says why", async ({ page }) => {
  test.setTimeout(60_000);
  const eventId = newEvent(300);
  const otherEvent = newEvent(300);
  await buyTwoSeats(page, eventId);
  const [first, second] = await myTickets(page);

  await openGate(page, otherEvent);
  await type(page, first!.code);
  await expect(verdict(page)).toHaveText("Wrong event");
  await expect(answer(page)).toContainText("This ticket is for Browser test");

  await openGate(page, eventId);
  await type(page, "0000 0000 0000 0000");
  await expect(verdict(page)).toHaveText("Not valid");
  await expect(answer(page).locator("> div")).toHaveCSS("background-color", RED);
  await expect(page.getByLabel("Ticket code")).toHaveValue("0000 0000 0000 0000");
  await type(page, first!.code.match(/.{4}/g)!.join(" ").toLowerCase());
  await expect(verdict(page)).toHaveText("Let in");
  await expect(answer(page)).toContainText("Floor, row A, seat 1");
  await expect(answer(page).locator("> div")).toHaveCSS("background-color", GREEN);
  await expect(page.getByLabel("Ticket code")).toHaveValue("");
  await type(page, second!.code);
  await expect(answer(page)).toContainText("Floor, row A, seat 2");
  await expect(verdict(page)).toHaveText("Let in");
  await type(page, first!.code);
  await expect(verdict(page)).toHaveText("Already used");
  await expect(answer(page)).toContainText(/came in with this ticket at \d/);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
});

test("someone still gets in when the answers to their scan are lost", async ({ page }) => {
  test.setTimeout(60_000);
  const eventId = newEvent(300);
  await buyTwoSeats(page, eventId);
  const [first] = await myTickets(page);
  await openGate(page, eventId);

  // The server uses the ticket, and the page never hears of it.
  await page.route("**/scans", async (route) => {
    await route.fetch();
    await route.abort();
  });
  await type(page, first!.code);
  await expect(page.getByRole("alert")).toContainText("Don't let this person in yet.", { timeout: 10_000 });
  await page.unroute("**/scans");
  await page.getByRole("button", { name: "Check ticket" }).click();
  await expect(verdict(page)).toHaveText("Let in");
  await expect(page.getByRole("alert")).toHaveCount(0);
});

test("without a camera, the page says what to do", async ({ page }) => {
  await page.addInitScript(() => {
    navigator.mediaDevices.getUserMedia = () => Promise.reject(new DOMException("", "NotAllowedError"));
  });
  const eventId = newEvent(300);
  await openGate(page, eventId);
  await page.getByRole("button", { name: "Start the camera" }).click();
  await expect(page.getByRole("alert")).toContainText("The camera is blocked.");

  await page.addInitScript(() => Object.defineProperty(navigator, "mediaDevices", { value: undefined }));
  await page.reload();
  await page.getByRole("button", { name: "Start the camera" }).click();
  await expect(page.getByRole("alert")).toContainText("only on HTTPS and on localhost");
});
