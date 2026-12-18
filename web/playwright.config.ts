import { defineConfig, devices } from "@playwright/test";

// Smoke tests for the dashboard against a mocked API (each test intercepts /v1/*).
// Run `npm run build` first; the static export in ./out is what gets served.
export default defineConfig({
  testDir: "./e2e",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : "list",
  use: { baseURL: "http://127.0.0.1:3100", trace: "retain-on-failure" },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
  webServer: {
    command: "node scripts/serve-static.mjs out 3100",
    url: "http://127.0.0.1:3100/",
    reuseExistingServer: !process.env.CI,
  },
});
