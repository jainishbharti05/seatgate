import { defineConfig, devices } from "@playwright/test";

// These tests use the real system that `make up` started.
export default defineConfig({
  testDir: "e2e",
  forbidOnly: !!process.env.CI,
  use: {
    baseURL: "http://localhost:8080",
    // Only for machines that already have a Chromium.
    launchOptions: { executablePath: process.env.CHROMIUM_PATH || undefined },
  },
  projects: [
    { name: "desktop", use: { viewport: { width: 1280, height: 800 } } },
    // The admin pages allow 10 sign-ins a minute, which one round nearly uses up.
    { name: "phone", use: { ...devices["Pixel 7"] }, testIgnore: "admin.spec.ts" },
  ],
});
