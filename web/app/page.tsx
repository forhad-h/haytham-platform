"use client";

import Link from "next/link";
import { useState } from "react";
import { RefreshCw, Rocket, Trash2 } from "lucide-react";

import { RunStatusBadge } from "@/components/run-status";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api, isActive, type Scenario } from "@/lib/api";
import { usePoll } from "@/lib/use-poll";

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export default function InstructorDashboard() {
  const scenarios = usePoll(api.scenarios, 60_000);
  const runs = usePoll(() => api.runs(), 3_000);
  const [team, setTeam] = useState("");
  const [message, setMessage] = useState<string>();
  const [busy, setBusy] = useState(false);

  const teamValid = UUID.test(team.trim());

  async function launch(sc: Scenario) {
    setBusy(true);
    setMessage(undefined);
    try {
      const run = await api.launch(sc.slug, team.trim());
      setMessage(`Launched ${sc.name} for team ${run.team_id.slice(0, 8)}.`);
      await runs.reload();
    } catch (e) {
      setMessage(`Launch failed: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setBusy(false);
    }
  }

  async function teardown(id: string) {
    setMessage(undefined);
    try {
      await api.teardown(id);
      await runs.reload();
    } catch (e) {
      setMessage(`Teardown failed: ${e instanceof Error ? e.message : String(e)}`);
    }
  }

  return (
    <div className="space-y-10">
      <section className="space-y-4">
        <div className="flex flex-wrap items-end justify-between gap-4">
          <div>
            <h1 className="text-3xl font-bold tracking-tight">Scenarios</h1>
            <p className="text-muted-foreground">Launch a range for a team. Each run gets its own isolated namespace.</p>
          </div>
          <div className="flex items-end gap-2">
            <div className="space-y-1.5">
              <Label htmlFor="team">Team ID</Label>
              <Input
                id="team"
                className="w-[22rem] font-mono"
                placeholder="00000000-0000-0000-0000-000000000000"
                value={team}
                onChange={(e) => setTeam(e.target.value)}
              />
            </div>
            <Button variant="outline" onClick={() => setTeam(crypto.randomUUID())}>
              New team
            </Button>
          </div>
        </div>
        {message && (
          <p role="status" className="text-sm" data-testid="message">
            {message}
          </p>
        )}
        {scenarios.error && <p className="text-sm text-destructive">Could not load scenarios: {scenarios.error}</p>}
        <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
          {scenarios.data?.map((sc) => (
            <Card key={sc.slug} data-testid={`scenario-${sc.slug}`}>
              <CardHeader>
                <CardTitle>{sc.name}</CardTitle>
                <CardDescription>{sc.description}</CardDescription>
              </CardHeader>
              <CardContent className="space-y-3 text-sm">
                <div className="flex flex-wrap gap-2">
                  <Badge variant="secondary">{sc.difficulty}</Badge>
                  <Badge variant="secondary">{sc.category}</Badge>
                  <Badge variant="outline">{sc.duration_minutes} min</Badge>
                </div>
                <p className="text-muted-foreground">Hosts: {sc.hosts.join(", ")}</p>
                {sc.mitre_techniques && sc.mitre_techniques.length > 0 && (
                  <p className="text-muted-foreground">ATT&amp;CK: {sc.mitre_techniques.join(", ")}</p>
                )}
              </CardContent>
              <CardFooter>
                <Button disabled={!teamValid || busy} onClick={() => launch(sc)}>
                  <Rocket className="h-4 w-4" aria-hidden />
                  Launch
                </Button>
                {!teamValid && <span className="ml-3 text-xs text-muted-foreground">Enter a team ID first</span>}
              </CardFooter>
            </Card>
          ))}
        </div>
      </section>

      <section className="space-y-4">
        <div className="flex items-center justify-between">
          <h2 className="text-2xl font-bold tracking-tight">Runs</h2>
          <Button variant="ghost" size="sm" onClick={() => runs.reload()}>
            <RefreshCw className="h-4 w-4" aria-hidden />
            Refresh
          </Button>
        </div>
        {runs.error && <p className="text-sm text-destructive">Could not load runs: {runs.error}</p>}
        <Card>
          <Table data-testid="runs-table">
            <TableHeader>
              <TableRow>
                <TableHead>Run</TableHead>
                <TableHead>Scenario</TableHead>
                <TableHead>Team</TableHead>
                <TableHead>Status</TableHead>
                <TableHead>Created</TableHead>
                <TableHead className="text-right">Actions</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {runs.data?.length === 0 && (
                <TableRow>
                  <TableCell colSpan={6} className="text-center text-muted-foreground">
                    No runs yet.
                  </TableCell>
                </TableRow>
              )}
              {runs.data?.map((r) => (
                <TableRow key={r.id} data-testid={`run-${r.id}`}>
                  <TableCell className="font-mono">
                    <Link href={`/run/?id=${r.id}`} className="underline underline-offset-4">
                      {r.id.slice(0, 8)}
                    </Link>
                  </TableCell>
                  <TableCell>{r.scenario}</TableCell>
                  <TableCell className="font-mono">{r.team_id.slice(0, 8)}</TableCell>
                  <TableCell>
                    <RunStatusBadge status={r.status} />
                  </TableCell>
                  <TableCell>{new Date(r.created_at).toLocaleString()}</TableCell>
                  <TableCell className="text-right">
                    {isActive(r) && (
                      <Button variant="destructive" size="sm" onClick={() => teardown(r.id)}>
                        <Trash2 className="h-4 w-4" aria-hidden />
                        Tear down
                      </Button>
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Card>
      </section>
    </div>
  );
}
