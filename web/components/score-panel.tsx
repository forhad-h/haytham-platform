"use client";

import { useCallback, useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { api, type Score } from "@/lib/api";

// ScorePanel shows a run's live score and objectives, and lets a trainee submit flags (Plan 20).
export function ScorePanel({ runId }: { runId: string }) {
  const [score, setScore] = useState<Score>();
  const [flag, setFlag] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [message, setMessage] = useState<string>();
  const [error, setError] = useState<string>();

  const load = useCallback(async () => {
    try {
      setScore(await api.score(runId));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, [runId]);

  useEffect(() => {
    void load();
    const t = setInterval(load, 5000);
    return () => clearInterval(t);
  }, [load]);

  async function submit() {
    if (!flag.trim()) return;
    setSubmitting(true);
    setMessage(undefined);
    setError(undefined);
    try {
      const res = await api.submitFlag(runId, flag.trim());
      if (res.captured && res.already) setMessage(`Already captured: ${res.objective}`);
      else if (res.captured) setMessage(`Captured ${res.objective}! Score is now ${res.score}.`);
      else setMessage("That's not a valid flag for this scenario.");
      setFlag("");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSubmitting(false);
    }
  }

  if (!score) {
    return error ? <p className="text-sm text-destructive">{error}</p> : <p className="text-sm text-muted-foreground">Loading score…</p>;
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Score: {score.score}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="grid gap-2 sm:grid-cols-2">
          {score.components.map((c) => (
            <div key={c.type} className="rounded-md border p-2 text-sm">
              <div className="flex justify-between">
                <span className="capitalize">{c.description || c.type}</span>
                <span className="font-mono">
                  {c.earned_points}
                  {c.max_points > 0 ? ` / ${c.max_points}` : ""}
                </span>
              </div>
            </div>
          ))}
        </div>

        <div>
          <p className="mb-1 text-sm font-medium">Objectives</p>
          <ul className="space-y-1 text-sm">
            {score.objectives.map((o) => (
              <li key={o.id} className="flex items-center gap-2">
                <span className={o.completed ? "text-[var(--text-success,inherit)]" : "text-muted-foreground"}>
                  {o.completed ? "✓" : "○"}
                </span>
                <span>{o.description}</span>
                <span className="ml-auto font-mono text-muted-foreground">{o.points}</span>
              </li>
            ))}
          </ul>
        </div>

        {score.flags_total > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <Input
              aria-label="Flag"
              className="max-w-xs"
              placeholder="Submit a flag"
              value={flag}
              onChange={(e) => setFlag(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && submit()}
            />
            <Button onClick={submit} disabled={submitting || !flag.trim()}>
              {submitting ? "Checking…" : "Submit flag"}
            </Button>
          </div>
        )}
        {message && <p className="text-sm">{message}</p>}
        {error && <p className="text-sm text-destructive">{error}</p>}
      </CardContent>
    </Card>
  );
}
