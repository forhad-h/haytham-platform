"use client";

import { useRouter, useSearchParams } from "next/navigation";
import { Suspense } from "react";

import { AccessInfo } from "@/components/access-info";
import { RunStatusBadge } from "@/components/run-status";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { api, isActive } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { usePoll } from "@/lib/use-poll";

// A trainee sees the runs of the teams they belong to (the API filters them). An instructor can pick
// any team to see what its trainees see.
function TraineeView() {
  const me = useMe();
  const router = useRouter();
  const picked = useSearchParams().get("team") ?? "";
  const teams = usePoll(api.teams, 30_000);
  const scenarios = usePoll(api.scenarios, 60_000);
  const runs = usePoll(() => api.runs(picked || undefined), 3_000, [picked]);
  const active = runs.data?.filter(isActive) ?? [];
  const instructor = me.role === "instructor";
  const teamName = (id: string) => teams.data?.find((t) => t.id === id)?.name ?? id.slice(0, 8);
  const ready = !instructor || picked;

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-3xl font-bold tracking-tight">Your range</h1>
        <p className="text-muted-foreground">
          {instructor
            ? "Pick a team to see its range the way its trainees do."
            : teams.data && teams.data.length > 0
              ? `Team ${teams.data.map((t) => t.name).join(", ")}`
              : "You are not on a team yet. Ask your instructor to add you."}
        </p>
      </div>
      {instructor && (
        <div className="space-y-1.5">
          <Label htmlFor="team">Team</Label>
          <select
            id="team"
            className="flex h-10 w-64 rounded-md border border-input bg-background px-3 text-sm"
            value={picked}
            onChange={(e) => router.push(`/trainee/?team=${encodeURIComponent(e.target.value)}`)}
          >
            <option value="">Choose a team…</option>
            {teams.data?.map((t) => (
              <option key={t.id} value={t.id}>
                {t.name}
              </option>
            ))}
          </select>
        </div>
      )}
      {runs.error && <p className="text-sm text-destructive">Could not load runs: {runs.error}</p>}
      {ready && runs.data && active.length === 0 && (
        <p className="text-muted-foreground" data-testid="no-run">
          Your team has no active run. Ask your instructor to launch one.
        </p>
      )}
      {ready &&
        active.map((r) => (
          <Card key={r.id} data-testid="trainee-run">
            <CardHeader>
              <div className="flex items-center gap-3">
                <CardTitle>{r.scenario}</CardTitle>
                <RunStatusBadge status={r.status} />
              </div>
              <CardDescription>
                Team {teamName(r.team_id)} · <span className="font-mono">{r.id}</span>
              </CardDescription>
            </CardHeader>
            <CardContent>
              <AccessInfo run={r} vmHosts={scenarios.data?.find((s) => s.slug === r.scenario)?.vm_hosts} />
            </CardContent>
          </Card>
        ))}
    </div>
  );
}

export default function TraineePage() {
  return (
    <Suspense fallback={<p className="text-muted-foreground">Loading…</p>}>
      <TraineeView />
    </Suspense>
  );
}
