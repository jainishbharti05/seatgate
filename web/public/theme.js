// Runs before the page is drawn, so that it never flashes in the wrong colours.
// A file of its own, because nginx tells browsers to refuse scripts inside a page.
// src/theme/theme.ts does the rest.
try {
  document.documentElement.dataset.theme = localStorage.getItem("seatgate-theme") ?? "";
} catch {
  // Without access to the storage, the page follows the system.
}
