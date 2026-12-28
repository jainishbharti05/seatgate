// Light and dark mode. styles.css has the colours, and follows the computer
// unless data-theme on the <html> element says otherwise. A line in index.html
// and wait.html sets that before anything is drawn, so no page flashes.

export type Theme = "light" | "dark";

const KEY = "seatgate-theme";
const PAPER: Record<Theme, string> = { light: "#ffffff", dark: "#17161a" }; // --bg in styles.css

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
  try {
    localStorage.setItem(KEY, next);
  } catch {
    // Without storage the choice lasts until the page is left.
  }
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
