import { defineConfig } from "@playwright/test";

// These tests use the real system that `make up` started.
export default defineConfig({
  testDir: "e2e",
  forbidOnly: !!process.env.CI,
  use: {
    baseURL: "http://localhost:8080",
    // Only for machines that already have a Chromium.
    launchOptions: { executablePath: process.env.CHROMIUM_PATH || undefined },
  },
});
