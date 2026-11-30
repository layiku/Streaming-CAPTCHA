import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  testDir: "./e2e",
  timeout: 30_000,
  retries: 0,
  use: {
    baseURL: process.env.E2E_BASE_URL ?? "http://127.0.0.1:8099",
    // Do not require a running local dev server — Go harness owns the server.
    headless: true,
    launchOptions: {
      // Allow autoplay without a user gesture (needed for the muted video element).
      args: ["--autoplay-policy=no-user-gesture-required"],
    },
  },
  projects: [
    {
      name: "chromium",
      use: { ...devices["Desktop Chrome"] },
    },
  ],
  // No webServer block — the Go E2E harness starts the server and passes
  // E2E_BASE_URL before invoking `npx playwright test`.
});
