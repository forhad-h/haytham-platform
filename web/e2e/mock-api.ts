import type { Page, Route } from "@playwright/test";

import type { Run, Scenario } from "../lib/api";

export const TEAM = "11111111-2222-4333-8444-555555555555";

export const dvwa: Scenario = {
  slug: "dvwa",
  name: "DVWA web exploitation",
  description: "A single PHP/MySQL web application with classic OWASP flaws.",
  difficulty: "beginner",
  category: "red-team",
  duration_minutes: 120,
  mitre_techniques: ["T1190"],
  objectives: [{ id: "sqli-users", description: "Extract the users table.", points: 100 }],
  hosts: ["dvwa", "dvwa-db"],
};

/**
 * A tiny in-memory orchestrator: launched runs start pending and turn running after `readyAfter`
 * polls of GET /v1/runs/{id} or /v1/runs, so the UI's live polling is exercised.
 */
export async function mockApi(page: Page, opts: { readyAfter?: number; access?: boolean } = {}) {
  const runs: Run[] = [];
  const polls = new Map<string, number>();
  const readyAfter = opts.readyAfter ?? 2;

  const advance = (r: Run) => {
    const n = (polls.get(r.id) ?? 0) + 1;
    polls.set(r.id, n);
    if (r.status === "pending" && n >= readyAfter) {
      r.status = "running";
      r.started_at = new Date().toISOString();
      if (opts.access) {
        r.access = [{ host: "dvwa", port: "http", url: `http://${r.id.slice(0, 12)}.range.localhost/` }];
      }
    }
    return r;
  };
  const json = (route: Route, status: number, body: unknown) =>
    route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

  await page.route("**/v1/**", async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const path = url.pathname;

    if (path === "/v1/scenarios") return json(route, 200, { scenarios: [dvwa] });
    if (path === "/v1/runs" && req.method() === "GET") {
      const team = url.searchParams.get("team_id");
      return json(route, 200, { runs: runs.filter((r) => !team || r.team_id === team).map(advance) });
    }
    if (path === "/v1/runs" && req.method() === "POST") {
      const body = req.postDataJSON() as { scenario: string; team_id: string };
      const id = crypto.randomUUID();
      const run: Run = {
        id,
        scenario_id: "aaaaaaaa-0000-4000-8000-000000000000",
        scenario: body.scenario,
        team_id: body.team_id,
        status: "pending",
        created_at: new Date().toISOString(),
        score: 0,
        cluster_namespace: "range-" + id.replace(/-/g, "").slice(0, 12),
      };
      runs.unshift(run);
      return json(route, 202, run);
    }
    const m = path.match(/^\/v1\/runs\/([^/]+)$/);
    const run = m && runs.find((r) => r.id === m[1]);
    if (!run) return json(route, 404, { error: "run not found" });
    if (req.method() === "DELETE") {
      run.status = "completed";
      run.ended_at = new Date().toISOString();
      return json(route, 202, run);
    }
    return json(route, 200, advance(run));
  });
  return runs;
}
