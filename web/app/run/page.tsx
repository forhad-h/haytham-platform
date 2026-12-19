"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { Suspense } from "react";

import { AccessInfo } from "@/components/access-info";
import { RunStatusBadge } from "@/components/run-status";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { api, isActive } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { usePoll } from "@/lib/use-poll";

function RunDetail() {
  const id = useSearchParams().get("id") ?? "";
  const me = useMe();
  const run = usePoll(() => api.run(id), 3_000, [id]);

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
            <AccessInfo run={r} />
          </CardContent>
        </Card>
      </div>
      {isActive(r) && me.role === "instructor" && (
        <Button
          variant="destructive"
          onClick={async () => {
            await api.teardown(r.id);
            await run.reload();
          }}
        >
          Tear down
        </Button>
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
