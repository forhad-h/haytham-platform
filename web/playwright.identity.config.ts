import { defineConfig, devices } from "@playwright/test";

// Browser login through a real dev Keycloak against a real orchestrator (--auth=oidc) that serves the
// exported dashboard. CI starts both before running this (see the "Identity e2e" job).
export default defineConfig({
  testDir: "./e2e-identity",
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : "list",
  use: { baseURL: process.env.HAYTHAM_URL ?? "http://127.0.0.1:8080", trace: "retain-on-failure" },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
