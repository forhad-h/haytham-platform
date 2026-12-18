import { expect, test } from "@playwright/test";

import { mockApi, TEAM } from "./mock-api";

test("instructor launches a run, watches it start and tears it down", async ({ page }) => {
  await mockApi(page);
  await page.goto("/");

  const card = page.getByTestId("scenario-dvwa");
  await expect(card).toContainText("DVWA web exploitation");
  await expect(card.getByRole("button", { name: "Launch" })).toBeDisabled();

  await page.getByLabel("Team ID").fill(TEAM);
  await card.getByRole("button", { name: "Launch" }).click();
  await expect(page.getByTestId("message")).toContainText("Launched DVWA web exploitation");

  const row = page.getByTestId("runs-table").locator("tbody tr").first();
  await expect(row).toContainText("dvwa");
  // Live polling moves the run from pending to running without a reload.
  await expect(row.getByTestId("run-status")).toHaveText("running", { timeout: 15_000 });

  await row.getByRole("button", { name: "Tear down" }).click();
  await expect(row.getByTestId("run-status")).toHaveText("completed");
  await expect(row.getByRole("button", { name: "Tear down" })).toHaveCount(0);
});

test("run page shows details and access", async ({ page }) => {
  const runs = await mockApi(page, { readyAfter: 1, access: true });
  await page.goto("/");
  await page.getByLabel("Team ID").fill(TEAM);
  await page.getByTestId("scenario-dvwa").getByRole("button", { name: "Launch" }).click();
  await expect(page.getByTestId("runs-table").locator("tbody tr")).toHaveCount(1);

  await page.goto(`/run/?id=${runs[0].id}`);
  await expect(page.getByRole("heading", { name: runs[0].id })).toBeVisible();
  await expect(page.getByTestId("run-status")).toHaveText("running");
  await expect(page.getByTestId("access-list")).toContainText(".range.localhost");
});

test("trainee sees their team's run and how to reach it", async ({ page }) => {
  await mockApi(page, { readyAfter: 1 });
  await page.goto(`/trainee/?team=${TEAM}`);
  await expect(page.getByTestId("no-run")).toBeVisible();

  // The instructor launches for the team (straight through the mocked API).
  await page.evaluate(
    (team) =>
      fetch("/v1/runs", { method: "POST", body: JSON.stringify({ scenario: "dvwa", team_id: team }) }).then((r) =>
        r.json(),
      ),
    TEAM,
  );

  const run = page.getByTestId("trainee-run");
  await expect(run).toBeVisible({ timeout: 10_000 });
  await expect(run.getByTestId("run-status")).toHaveText("running", { timeout: 10_000 });
  await expect(run.getByTestId("access-port-forward")).toContainText("kubectl -n range-");
});
