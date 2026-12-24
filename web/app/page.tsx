"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { Download, RefreshCw, Rocket, Trash2 } from "lucide-react";

import { RunStatusBadge } from "@/components/run-status";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { TeamsPanel } from "@/components/teams-panel";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api, isActive, type Scenario } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { usePoll } from "@/lib/use-poll";

export default function Home() {
  const me = useMe();
  const router = useRouter();
  useEffect(() => {
    if (me.role !== "instructor") router.replace("/trainee/");
  }, [me.role, router]);
  return me.role === "instructor" ? <InstructorDashboard /> : null;
}

function InstructorDashboard() {
  const scenarios = usePoll(api.scenarios, 60_000);
  const runs = usePoll(() => api.runs(), 3_000);
  const teams = usePoll(api.teams, 10_000);
  const [team, setTeam] = useState("");
  const [message, setMessage] = useState<string>();
  const [busy, setBusy] = useState(false);

  const teamName = (id: string) => teams.data?.find((t) => t.id === id)?.name ?? id.slice(0, 8);
  const teamValid = !!teams.data?.some((t) => t.id === team);

  async function launch(sc: Scenario) {
    setBusy(true);
    setMessage(undefined);
    try {
      const run = await api.launch(sc.slug, team.trim());
      setMessage(`Launched ${sc.name} for team ${teamName(run.team_id)}.`);
      await runs.reload();
    } catch (e) {
      setMessage(`Launch failed: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setBusy(false);
    }
  }

  async function exportScenario(slug: string) {
    setMessage(undefined);
    try {
      const detail = await api.scenario(slug);
      const blob = new Blob([detail.yaml], { type: "application/yaml" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `${slug}.yaml`;
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      setMessage(`Export failed: ${e instanceof Error ? e.message : String(e)}`);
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
          <div className="space-y-1.5">
            <Label htmlFor="team">Launch for team</Label>
            <select
              id="team"
              className="flex h-10 w-64 rounded-md border border-input bg-background px-3 text-sm"
              value={team}
              onChange={(e) => setTeam(e.target.value)}
            >
              <option value="">Choose a team…</option>
              {teams.data?.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.name}
                </option>
              ))}
            </select>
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
                  {sc.version && (
                    <Badge variant="outline" title="Content version">
                      v:{sc.version.slice(0, 7)}
                    </Badge>
                  )}
                </div>
                <p className="text-muted-foreground">Hosts: {sc.hosts.join(", ")}</p>
                {sc.mitre_techniques && sc.mitre_techniques.length > 0 && (
                  <p className="text-muted-foreground">ATT&amp;CK: {sc.mitre_techniques.join(", ")}</p>
                )}
              </CardContent>
              <CardFooter className="gap-2">
                <Button disabled={!teamValid || busy} onClick={() => launch(sc)}>
                  <Rocket className="h-4 w-4" aria-hidden />
                  Launch
                </Button>
                <Button variant="ghost" size="sm" onClick={() => exportScenario(sc.slug)}>
                  <Download className="h-4 w-4" aria-hidden />
                  Export
                </Button>
                {!teamValid && <span className="ml-1 text-xs text-muted-foreground">Choose a team first</span>}
              </CardFooter>
            </Card>
          ))}
        </div>
      </section>

      <TeamsPanel teams={teams.data} reload={teams.reload} />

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
                  <TableCell>{teamName(r.team_id)}</TableCell>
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
