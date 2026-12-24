"use client";

import { useCallback, useEffect, useState } from "react";

import { SessionReplay } from "@/components/session-replay";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { api, type SessionSummary } from "@/lib/api";

// SessionsPanel lists a run's recorded terminal sessions and opens a replay player for one (Plan 25,
// instructor-only).
export function SessionsPanel({ runId }: { runId: string }) {
  const [sessions, setSessions] = useState<SessionSummary[]>();
  const [open, setOpen] = useState<string>();
  const [error, setError] = useState<string>();

  const load = useCallback(async () => {
    try {
      setSessions(await api.sessions(runId));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, [runId]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between">
        <CardTitle>Session replay</CardTitle>
        <Button size="sm" variant="ghost" onClick={() => void load()}>
          Refresh
        </Button>
      </CardHeader>
      <CardContent className="space-y-3">
        {error && <p className="text-sm text-destructive">{error}</p>}
        {sessions && sessions.length === 0 && (
          <p className="text-sm text-muted-foreground">No terminal sessions recorded yet.</p>
        )}
        {sessions?.map((s) => (
          <div key={s.id} className="rounded-md border">
            <button
              type="button"
              className="flex w-full items-center justify-between px-3 py-2 text-left text-sm hover:bg-muted"
              onClick={() => setOpen((o) => (o === s.id ? undefined : s.id))}
            >
              <span>
                <span className="font-medium">{s.user}</span>{" "}
                <span className="text-muted-foreground">({s.role})</span>
              </span>
              <span className="font-mono text-xs text-muted-foreground">
                {new Date(s.started_at).toLocaleTimeString()}
                {s.ended_at ? "" : " · live"}
              </span>
            </button>
            {open === s.id && (
              <div className="border-t p-3">
                <SessionReplay runId={runId} sessionId={s.id} />
              </div>
            )}
          </div>
        ))}
      </CardContent>
    </Card>
  );
}
