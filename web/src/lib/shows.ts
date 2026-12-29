// How shows are described on every page.
import type { Availability, Category, Title } from "../api/types";

const CATEGORIES: Record<Category, string> = {
  movie: "Movie",
  concert: "Concert",
  comedy: "Comedy",
  theatre: "Theatre",
  sport: "Sports",
};

/** The categories in the order in which people choose from them. */
export const categories = Object.entries(CATEGORIES) as [Category, string][];

export const categoryName = (title: Pick<Title, "category">) => CATEGORIES[title.category];

/** What to say about how many seats are left. Nothing while there are plenty. */
export const availabilityLabel: Record<Availability, string> = {
  available: "",
  filling_fast: "Filling fast",
  almost_full: "Almost full",
  sold_out: "Sold out",
};

/** True once the sale has started. */
export const isOnSale = (showtime: { sale_starts_at: string }, now: number) => Date.parse(showtime.sale_starts_at) <= now;

/** Late people still need their ticket and the gate, so a show is over only some hours after its start. */
const OVER_AFTER_MS = 4 * 60 * 60 * 1000;

export const isOver = (showtime: { starts_at: string }, now: number) => Date.parse(showtime.starts_at) + OVER_AFTER_MS < now;
