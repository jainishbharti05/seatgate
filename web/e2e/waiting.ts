import type { Page } from "@playwright/test";

/** What the waiting page says to someone with this many people before them. */
export const inLine = (page: Page, ahead: number) =>
  page.getByRole("heading", { name: ahead === 0 ? "You are next in line" : ahead === 1 ? "1 person is ahead of you" : `${ahead} people are ahead of you` });
