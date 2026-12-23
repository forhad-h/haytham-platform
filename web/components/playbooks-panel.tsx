"use client";

import { useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { api, type Playbook, type PlaybookResult } from "@/lib/api";

// PlaybooksPanel runs an attack playbook (a chain of technique tests) against a run (Plan 17).
export function PlaybooksPanel({ runId }: { runId: string }) {
  const [playbooks, setPlaybooks] = useState<Playbook[]>();
  const [choice, setChoice] = useState("");
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<string>();
  const [result, setResult] = useState<PlaybookResult>();

  useEffect(() => {
    let live = true;
    api
      .playbooks()
      .then((p) => {
        if (!live) return;
        setPlaybooks(p);
        setChoice(p[0]?.id ?? "");
      })
      .catch((e) => live && setError(e instanceof Error ? e.message : String(e)));
    return () => {
      live = false;
    };
  }, []);

  async function run() {
    setRunning(true);
    setError(undefined);
    setResult(undefined);
    try {
      setResult(await api.runPlaybook(runId, choice));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setRunning(false);
    }
  }

  if (!playbooks) {
    return error ? <p className="text-sm text-destructive">{error}</p> : <p className="text-sm text-muted-foreground">Loading playbooks…</p>;
  }

  const selected = playbooks.find((p) => p.id === choice);
  const selectClass = "rounded-md border border-input bg-background px-2 py-1 text-sm";

  return (
    <Card>
      <CardHeader>
        <CardTitle>Attack playbooks</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-sm text-muted-foreground">Run a chain of technique tests across ATT&amp;CK tactics.</p>
        <div className="flex flex-wrap items-center gap-2">
          <select aria-label="Playbook" className={selectClass} value={choice} onChange={(e) => setChoice(e.target.value)}>
            {playbooks.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name} ({p.steps.length} steps)
              </option>
            ))}
          </select>
          <Button onClick={run} disabled={running || !choice}>
            {running ? "Running…" : "Run playbook"}
          </Button>
        </div>
        {selected && <p className="text-sm text-muted-foreground">{selected.description}</p>}
        {error && <p className="text-sm text-destructive">{error}</p>}
        {result && (
          <ol className="space-y-1 text-sm">
            {result.steps.map((s, i) => (
              <li key={i} className="flex items-baseline gap-2">
                <span aria-hidden>{s.skipped ? "·" : s.succeeded ? "✓" : "✗"}</span>
                <span className="w-40 shrink-0 text-muted-foreground">{s.tactic}</span>
                <span>
                  {s.name}
                  {s.summary ? <span className="text-muted-foreground"> — {s.summary}</span> : null}
                </span>
              </li>
            ))}
            {!result.completed && <li className="text-destructive">Playbook stopped at a failing step.</li>}
          </ol>
        )}
      </CardContent>
    </Card>
  );
}
