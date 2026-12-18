"use client";

import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useState } from "react";

import { AccessInfo } from "@/components/access-info";
import { RunStatusBadge } from "@/components/run-status";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { api, isActive } from "@/lib/api";
import { usePoll } from "@/lib/use-poll";

// Until identity arrives (Plan 04) a trainee picks their team by ID; the instructor shares it.
function TraineeView() {
  const router = useRouter();
  const team = useSearchParams().get("team") ?? "";
  const [draft, setDraft] = useState(team);
  const runs = usePoll(() => (team ? api.runs(team) : Promise.resolve([])), 3_000, [team]);
  const active = runs.data?.filter(isActive) ?? [];

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-3xl font-bold tracking-tight">Your range</h1>
        <p className="text-muted-foreground">See your team&apos;s run and how to reach it.</p>
      </div>
      <form
        className="flex items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          router.push(`/trainee/?team=${encodeURIComponent(draft.trim())}`);
        }}
      >
        <div className="space-y-1.5">
          <Label htmlFor="team">Team ID</Label>
          <Input id="team" className="w-[22rem] font-mono" value={draft} onChange={(e) => setDraft(e.target.value)} />
        </div>
        <Button type="submit">Show</Button>
      </form>
      {runs.error && <p className="text-sm text-destructive">Could not load runs: {runs.error}</p>}
      {team && runs.data && active.length === 0 && (
        <p className="text-muted-foreground" data-testid="no-run">
          Your team has no active run. Ask your instructor to launch one.
        </p>
      )}
      {active.map((r) => (
        <Card key={r.id} data-testid="trainee-run">
          <CardHeader>
            <div className="flex items-center gap-3">
              <CardTitle>{r.scenario}</CardTitle>
              <RunStatusBadge status={r.status} />
            </div>
            <CardDescription className="font-mono">{r.id}</CardDescription>
          </CardHeader>
          <CardContent>
            <AccessInfo run={r} />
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
