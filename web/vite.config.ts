import react from "@vitejs/plugin-react";
import type { Plugin } from "vite";
import { defineConfig } from "vitest/config";

// What nginx does in deploy/nginx/default.conf.
const waitingPage: Plugin = {
  name: "waiting-page",
  configureServer(server) {
    server.middlewares.use((req, _res, next) => {
      if (/^\/events\/[^/]+\/wait$/.test(req.url ?? "")) req.url = "/wait.html";
      next();
    });
  },
};

export default defineConfig({
  plugins: [react(), waitingPage],
  // Two pages, so that people in line don't load React and the seat map.
  build: {
    rolldownOptions: { input: ["index.html", "wait.html"] },
    // Small files become part of the stylesheet, but our Content-Security-Policy
    // allows only fonts that come from our own address.
    assetsInlineLimit: (file) => (file.endsWith(".woff2") ? false : undefined),
  },
  // The browser tests in e2e/ belong to Playwright.
  test: { include: ["src/**/*.test.ts"] },
  // `make web` uses the API that `make up` started.
  server: { proxy: { "/api": "http://localhost:8080" } },
});
