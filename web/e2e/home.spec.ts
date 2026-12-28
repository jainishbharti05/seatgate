import { expect, test, type Page } from "@playwright/test";
import type { ListedShowtime, ListedTitle } from "../src/api/types";

// The list is made up here, so that the filters have something certain to find.
// Everything is in the time of India, like the browser.
test.use({ timezoneId: "Asia/Kolkata", locale: "en-US" });
const NOW = new Date("2027-01-04T12:00:00+05:30"); // a Monday

type Extra = Partial<ListedShowtime>;
const time = (at: string, extra: Extra = {}): ListedShowtime => ({
  event_id: crypto.randomUUID(), starts_at: new Date(`2027-01-${at}+05:30`).toISOString(), sale_starts_at: "2027-01-01T00:00:00Z",
  from_cents: 2000, availability: "available", venue: "Main Hall", city: "Mumbai", time_zone: "Asia/Kolkata", ...extra,
});
const title = (name: string, category: ListedTitle["category"], languages: string[], ...showtimes: ListedShowtime[]): ListedTitle => ({
  id: crypto.randomUUID(), name, category, artwork: "", poster_url: "", tmdb_id: null, description: "", languages, duration_minutes: 90, min_age: 0, showtimes,
});

const TITLES = [
  title("Early Film", "movie", ["Hindi"], time("04T18:00", { availability: "sold_out" }), time("05T18:00", { from_cents: 950, availability: "almost_full" })),
  title("Late Jokes", "comedy", ["English"], time("05T21:00", { venue: "The Cellar", availability: "filling_fast" })),
  title("Full House", "theatre", ["English"], time("06T19:00", { from_cents: 6000, availability: "sold_out" })),
  title("Next Month", "concert", ["Hindi"], time("30T20:00", { sale_starts_at: "2027-01-10T04:30:00Z" })),
  title("Far Away", "concert", ["Kannada"], time("05T20:00", { city: "Bengaluru" })),
];

async function open(page: Page, address = "/", titles = TITLES) {
  await page.clock.setFixedTime(NOW);
  await page.route("**/api/titles", (route) => route.fulfill({ json: { titles }, headers: { Date: NOW.toUTCString() } }));
  await page.goto(address);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
}

const onSale = (page: Page) => page.getByRole("region", { name: "On sale in" });
const shows = (page: Page) => onSale(page).getByRole("list").getByRole("heading");
const comingSoon = (page: Page) => page.getByRole("region", { name: "Coming soon" });
/** The large one above the list. */
const featured = (page: Page) => page.getByRole("link", { name: "See times" });
const card = (page: Page, name: string) => page.getByRole("listitem").getByRole("link", { name });
const press = (page: Page, name: string) => page.getByRole("button", { name, exact: true }).click();

test("the first show with free seats is on top, and the others follow in a list", async ({ page }) => {
  await open(page);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("On sale in Mumbai");
  await expect(featured(page)).toContainText("Early Film");
  await expect(featured(page)).toContainText("Main Hall, Mon, Jan 4 to Tue, Jan 5");
  await expect(shows(page)).toHaveText(["Late Jokes", "Full House"]);
  await expect(page.getByRole("status")).toHaveText("3 shows");
});

test("each card shows the next time that can still be booked, and how full it is", async ({ page }) => {
  await open(page);
  await press(page, "Movies"); // so that the featured one is in the list as well
  await expect(card(page, "Early Film")).toContainText("Tue, Jan 5, 6:00 PM, 2 showtimes, from $9.50");
  await expect(card(page, "Early Film")).toContainText("Almost full");
  await press(page, "Everything");
  await expect(card(page, "Late Jokes")).toContainText("Filling fast");
  await expect(card(page, "Full House")).toContainText("Sold out");
});

test("filters narrow the list, and a reload keeps them", async ({ page }) => {
  await open(page);
  await press(page, "Comedy");
  await expect(shows(page)).toHaveText(["Late Jokes"]);
  await press(page, "Everything");
  await press(page, "Tue 5 January");
  await expect(shows(page)).toHaveText(["Early Film", "Late Jokes"]);
  await page.getByLabel("Language").selectOption("Hindi");
  await expect(shows(page)).toHaveText(["Early Film"]);
  await page.reload();
  await expect(shows(page)).toHaveText(["Early Film"]);
  await expect(page.getByRole("button", { name: "Tue 5 January" })).toHaveAttribute("aria-pressed", "true");

  await press(page, "Clear filters");
  await page.getByLabel("Price").selectOption({ label: "Up to $10" });
  await expect(shows(page)).toHaveText(["Early Film"]);
  await page.getByLabel("Price").selectOption({ label: "Any price" });
  await page.getByRole("searchbox").fill("cellar");
  await expect(shows(page)).toHaveText(["Late Jokes"]);
  await expect(featured(page)).toHaveCount(0);
  await page.getByRole("searchbox").fill("nothing like this");
  await expect(page.getByRole("status")).toContainText("0 shows fit all of these filters.");
  await press(page, "Clear filters");
  await expect(shows(page)).toHaveCount(2);
  await expect(page).toHaveURL("/");
});

test("what is not on sale yet has its own list with the start of the sale", async ({ page }) => {
  await open(page);
  await expect(comingSoon(page).getByRole("listitem")).toHaveCount(1);
  await expect(card(page, "Next Month")).toContainText("On sale Sun, Jan 10, 10:00 AM");
  await page.getByRole("searchbox").fill("cellar");
  await expect(comingSoon(page)).toHaveCount(0);
});

test("a search on another page leads to the results", async ({ page }) => {
  await open(page);
  await page.goto(`/titles/${crypto.randomUUID()}`);
  await page.getByRole("searchbox").fill("cellar");
  await page.getByRole("searchbox").press("Enter");
  await expect(page).toHaveURL("/?q=cellar");
  await expect(shows(page)).toHaveText(["Late Jokes"]);
});

test("the city is remembered", async ({ page }) => {
  await open(page);
  await page.getByLabel("City").selectOption("Bengaluru");
  await expect(featured(page)).toContainText("Far Away");
  await page.reload();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("On sale in Bengaluru");
});

test.describe("from another time zone", () => {
  test.use({ timezoneId: "America/New_York" });
  test("times are those of the venue, and the page says so", async ({ page }) => {
    await open(page);
    await expect(card(page, "Late Jokes")).toContainText("9:00 PM");
    await expect(page.getByRole("status")).toContainText("Times are local to the venue.");
  });
});

test("the soonest show in this city comes first, whatever plays elsewhere", async ({ page }) => {
  const elsewhere = title("Late Here", "movie", [], time("04T14:00", { city: "Delhi" }), time("08T18:00"));
  await open(page, "/", [elsewhere, ...TITLES]);
  await expect(shows(page)).toHaveText(["Late Jokes", "Full House", "Late Here"]);
});

test("a film from TMDB shows its poster and the credit that TMDB asks for", async ({ page }) => {
  const fromTmdb = (name: string, file: string) => ({
    ...title(name, "movie", [], time("05T18:00")), tmdb_id: 7, poster_url: `/api/titles/${file}/poster`,
  });
  await page.route("**/api/titles/good/poster", (route) => route.fulfill({
    contentType: "image/svg+xml", body: '<svg xmlns="http://www.w3.org/2000/svg" width="342" height="513"/>',
  }));
  await page.route("**/api/titles/lost/poster", (route) => route.fulfill({ status: 404, json: {} }));
  await open(page, "/", [fromTmdb("With Poster", "good"), fromTmdb("Poster Is Gone", "lost"), ...TITLES]);
  await press(page, "Movies"); // so that all of them are in the list

  await expect(card(page, "With Poster").locator("img")).toBeVisible();
  await card(page, "Poster Is Gone").scrollIntoViewIfNeeded();
  await expect(card(page, "Poster Is Gone").locator("img")).toHaveCount(0);
  await expect(card(page, "Poster Is Gone").locator("canvas")).toBeVisible();
  const credit = page.getByText("This product uses the TMDB API but is not endorsed or certified by TMDB.");
  await expect(credit).toBeVisible();
  await expect(page.getByRole("link", { name: "The Movie Database (TMDB)" })).toHaveAttribute("href", "https://www.themoviedb.org");
  await press(page, "Comedy");
  await expect(shows(page)).toHaveCount(1);
  await expect(credit).toHaveCount(0);
});

test("a list that can't be loaded says so", async ({ page }) => {
  await page.route("**/api/titles", (route) => route.fulfill({ status: 404, json: {} }));
  await page.goto("/");
  await expect(page.getByRole("alert")).toContainText("could not be loaded");
});
