"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { Suspense, useState } from "react";

import { AccessInfo } from "@/components/access-info";
import { AtomicsPanel } from "@/components/atomics-panel";
import { CoveragePanel } from "@/components/coverage-panel";
import { EventsPanel } from "@/components/events-panel";
import { PlaybooksPanel } from "@/components/playbooks-panel";
import { RunStatusBadge } from "@/components/run-status";
import { AfterActionReportPanel } from "@/components/after-action-report";
import { ScorePanel } from "@/components/score-panel";
import { SessionsPanel } from "@/components/sessions-panel";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { api, isActive } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { usePoll } from "@/lib/use-poll";

function RunDetail() {
  const id = useSearchParams().get("id") ?? "";
  const me = useMe();
  const run = usePoll(() => api.run(id), 3_000, [id]);
  const scenarios = usePoll(api.scenarios, 60_000);
  const [actionError, setActionError] = useState<string>();
  async function act(f: () => Promise<unknown>) {
    setActionError(undefined);
    try {
      await f();
      await run.reload();
    } catch (e) {
      setActionError(e instanceof Error ? e.message : String(e));
    }
  }

  if (!id) return <p>No run selected.</p>;
  if (run.error && !run.data) return <p className="text-destructive">Could not load run: {run.error}</p>;
  if (!run.data) return <p className="text-muted-foreground">Loading…</p>;
  const r = run.data;

  return (
    <div className="space-y-6">
      <Link href={me.role === "instructor" ? "/" : "/trainee/"} className="text-sm text-muted-foreground hover:text-foreground">
        ← All runs
      </Link>
      <div className="flex items-center gap-3">
        <h1 className="font-mono text-2xl font-bold">{r.id}</h1>
        <RunStatusBadge status={r.status} />
      </div>
      {r.status_reason && <p className="text-sm text-destructive">{r.status_reason}</p>}
      <div className="grid gap-4 md:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>Details</CardTitle>
          </CardHeader>
          <CardContent>
            <dl className="grid grid-cols-[8rem_1fr] gap-y-2 text-sm">
              <dt className="text-muted-foreground">Scenario</dt>
              <dd>{r.scenario}</dd>
              <dt className="text-muted-foreground">Team</dt>
              <dd className="font-mono">{r.team_id}</dd>
              <dt className="text-muted-foreground">Namespace</dt>
              <dd className="font-mono">{r.cluster_namespace}</dd>
              <dt className="text-muted-foreground">Created</dt>
              <dd>{new Date(r.created_at).toLocaleString()}</dd>
              {r.started_at && (
                <>
                  <dt className="text-muted-foreground">Started</dt>
                  <dd>{new Date(r.started_at).toLocaleString()}</dd>
                </>
              )}
              {r.expires_at && !r.ended_at && (
                <>
                  <dt className="text-muted-foreground">Expires</dt>
                  <dd data-testid="expires-at">{new Date(r.expires_at).toLocaleString()}</dd>
                </>
              )}
              {r.ended_at && (
                <>
                  <dt className="text-muted-foreground">Ended</dt>
                  <dd>{new Date(r.ended_at).toLocaleString()}</dd>
                </>
              )}
            </dl>
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Access</CardTitle>
          </CardHeader>
          <CardContent>
            <AccessInfo run={r} vmHosts={scenarios.data?.find((s) => s.slug === r.scenario)?.vm_hosts} />
          </CardContent>
        </Card>
      </div>
      {r.status === "running" && <ScorePanel runId={r.id} />}
      {r.status === "running" && me.role === "instructor" && <AtomicsPanel runId={r.id} />}
      {r.status === "running" && me.role === "instructor" && <PlaybooksPanel runId={r.id} />}
      {r.status === "running" && me.role === "instructor" && <EventsPanel runId={r.id} />}
      {r.status === "running" && me.role === "instructor" && <CoveragePanel runId={r.id} />}
      {me.role === "instructor" && <SessionsPanel runId={r.id} />}
      {me.role === "instructor" && <AfterActionReportPanel runId={r.id} />}
      {actionError && <p className="text-sm text-destructive">{actionError}</p>}
      {isActive(r) && me.role === "instructor" && (
        <div className="flex gap-2">
          {r.status === "running" && (
            <Button variant="outline" onClick={() => act(() => api.pause(r.id))}>
              Pause
            </Button>
          )}
          {r.status === "paused" && (
            <Button variant="outline" onClick={() => act(() => api.resume(r.id))}>
              Resume
            </Button>
          )}
          <Button variant="destructive" onClick={() => act(() => api.teardown(r.id))}>
            Tear down
          </Button>
        </div>
      )}
    </div>
  );
}

export default function RunPage() {
  return (
    <Suspense fallback={<p className="text-muted-foreground">Loading…</p>}>
      <RunDetail />
    </Suspense>
  );
}
