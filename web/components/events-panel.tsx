"use client";

import { useCallback, useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { api, type RangeEvent } from "@/lib/api";

// EventsPanel shows the range's telemetry feed and lets an instructor collect a host snapshot (Plan 18).
export function EventsPanel({ runId }: { runId: string }) {
  const [events, setEvents] = useState<RangeEvent[]>();
  const [attackerOnly, setAttackerOnly] = useState(false);
  const [collecting, setCollecting] = useState(false);
  const [error, setError] = useState<string>();

  const load = useCallback(async () => {
    try {
      setEvents(await api.events(runId, { attacker: attackerOnly || undefined, limit: 100 }));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, [runId, attackerOnly]);

  useEffect(() => {
    let live = true;
    void load().finally(() => {
      if (!live) return;
    });
    const t = setInterval(load, 5000);
    return () => {
      live = false;
      clearInterval(t);
    };
  }, [load]);

  async function collect() {
    setCollecting(true);
    setError(undefined);
    try {
      await api.collect(runId);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setCollecting(false);
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Range telemetry</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-sm text-muted-foreground">
          Events collected from the range: adversary actions, host processes and listening sockets. Attacker
          activity is tagged so the blue team can separate it from the noise.
        </p>
        <div className="flex flex-wrap items-center gap-2">
          <Button onClick={collect} disabled={collecting}>
            {collecting ? "Collecting…" : "Collect host snapshot"}
          </Button>
          <label className="flex items-center gap-1.5 text-sm">
            <input type="checkbox" checked={attackerOnly} onChange={(e) => setAttackerOnly(e.target.checked)} />
            Attacker only
          </label>
        </div>
        {error && <p className="text-sm text-destructive">{error}</p>}
        {events && events.length === 0 && (
          <p className="text-sm text-muted-foreground">No events yet. Run a technique test or collect a snapshot.</p>
        )}
        {events && events.length > 0 && (
          <div className="max-h-80 overflow-auto rounded-md border">
            <table className="w-full text-left text-xs">
              <thead className="sticky top-0 bg-muted">
                <tr>
                  <th className="px-2 py-1 font-medium">Time</th>
                  <th className="px-2 py-1 font-medium">Source</th>
                  <th className="px-2 py-1 font-medium">Type</th>
                  <th className="px-2 py-1 font-medium">Technique</th>
                  <th className="px-2 py-1 font-medium">Detail</th>
                </tr>
              </thead>
              <tbody>
                {events.map((e) => (
                  <tr key={e.id} className={e.is_attacker ? "bg-destructive/5" : undefined}>
                    <td className="whitespace-nowrap px-2 py-1 font-mono text-muted-foreground">
                      {new Date(e.ts).toLocaleTimeString()}
                    </td>
                    <td className="whitespace-nowrap px-2 py-1 font-mono">
                      {e.source_id || e.source_type}
                      {e.is_attacker && <span className="ml-1 text-destructive">●</span>}
                    </td>
                    <td className="whitespace-nowrap px-2 py-1">{e.event_type}</td>
                    <td className="whitespace-nowrap px-2 py-1 font-mono">{e.mitre_technique || "—"}</td>
                    <td className="px-2 py-1 font-mono text-muted-foreground">{detail(e)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CardContent>
    </Card>
  );
}

function detail(e: RangeEvent): string {
  const p = e.payload ?? {};
  if (typeof p.command === "string") return p.command;
  if (typeof p.local === "string") return p.local;
  if (typeof p.atomic === "string") return p.atomic;
  if (typeof p.playbook === "string") return p.playbook;
  const keys = Object.keys(p);
  return keys.length ? JSON.stringify(p) : "";
}
