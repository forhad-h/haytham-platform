import { expect, test, type Page } from "@playwright/test";

async function signIn(page: Page, username: string) {
  await page.goto("/");
  await page.getByRole("button", { name: "Sign in" }).click();
  // Keycloak's login form.
  await page.locator("#username").fill(username);
  await page.locator("#password").fill(username);
  await page.locator("#kc-login").click();
}

test("instructor signs in and sees the instructor dashboard", async ({ page }) => {
  await signIn(page, "instructor1");
  await expect(page.getByTestId("current-user")).toContainText("instructor");
  await expect(page.getByRole("heading", { name: "Scenarios" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Teams" })).toBeVisible();
});

test("trainee signs in, lands on their range and cannot launch", async ({ page }) => {
  await signIn(page, "trainee1");
  await expect(page).toHaveURL(/\/trainee\/$/);
  await expect(page.getByTestId("current-user")).toContainText("trainee");
  // scripts/e2e-identity.sh put trainee1 on a red-* team before this runs.
  await expect(page.getByText(/^Team red-/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Launch" })).toHaveCount(0);

  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByRole("button", { name: "Sign in" })).toBeVisible({ timeout: 15_000 });
});
