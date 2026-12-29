// Light and dark mode. styles/tokens.css has the colours, and follows the computer
// unless data-theme on the <html> element says otherwise. public/theme.js
// sets that before anything is drawn, so no page flashes.
import { browserStorage } from "../lib/storage";

export type Theme = "light" | "dark";

const KEY = "seatgate-theme";
const PAPER: Record<Theme, string> = { light: "#fdf4f6", dark: "#16141b" }; // --bg in styles/tokens.css

const system = matchMedia("(prefers-color-scheme: dark)");
const listeners = new Set<() => void>();

export function currentTheme(): Theme {
  const picked = document.documentElement.dataset.theme;
  if (picked === "light" || picked === "dark") return picked;
  return system.matches ? "dark" : "light";
}

/** What the switch in the header does next. Its icon has no text of its own. */
export const themeSwitchName = () => (currentTheme() === "dark" ? "Switch to light mode" : "Switch to dark mode");

/** Calls back when the visitor or their computer changes the theme. */
export function onThemeChange(listener: () => void) {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

function changed() {
  // Phones colour the bar around the page with this.
  document.querySelector('meta[name="theme-color"]')?.setAttribute("content", PAPER[currentTheme()]);
  for (const listener of listeners) listener();
}

export function switchTheme() {
  const next = currentTheme() === "dark" ? "light" : "dark";
  document.documentElement.dataset.theme = next;
  browserStorage.set(KEY, next);
  changed();
}

system.addEventListener("change", changed);
// Another tab switched.
addEventListener("storage", (e) => {
  if (e.key !== KEY) return;
  document.documentElement.dataset.theme = e.newValue ?? "";
  changed();
});
changed();
