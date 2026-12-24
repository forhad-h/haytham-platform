"use client";

import { type CSSProperties, useEffect, useMemo, useState } from "react";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { api, type Coverage, type CoverageTechnique } from "@/lib/api";

// CoveragePanel shows a run's ATT&CK technique coverage as a heatmap grouped by tactic, and exports a
// MITRE Navigator layer (Plan 22).
export function CoveragePanel({ runId }: { runId: string }) {
  const [cov, setCov] = useState<Coverage>();
  const [error, setError] = useState<string>();

  useEffect(() => {
    let live = true;
    const load = () =>
      api
        .coverage(runId)
        .then((c) => live && setCov(c))
        .catch((e) => live && setError(e instanceof Error ? e.message : String(e)));
    void load();
    const t = setInterval(load, 5000);
    return () => {
      live = false;
      clearInterval(t);
    };
  }, [runId]);

  const byTactic = useMemo(() => {
    const groups: Record<string, CoverageTechnique[]> = {};
    for (const t of cov?.techniques ?? []) {
      const key = t.tactic || "other";
      (groups[key] ??= []).push(t);
    }
    return Object.entries(groups).sort(([a], [b]) => a.localeCompare(b));
  }, [cov]);

  async function download() {
    try {
      const layer = await api.coverageNavigator(runId);
      const blob = new Blob([JSON.stringify(layer, null, 2)], { type: "application/json" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = "haytham-coverage.json";
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  if (!cov) {
    return error ? <p className="text-sm text-destructive">{error}</p> : <p className="text-sm text-muted-foreground">Loading coverage…</p>;
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>
          ATT&amp;CK coverage: {cov.executed}/{cov.planned} planned executed
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-sm text-muted-foreground">
          Techniques this scenario plans and which the adversary has actually run. Export the layer to open
          it in the MITRE ATT&amp;CK Navigator.
        </p>
        <div className="space-y-2">
          {byTactic.map(([tactic, techs]) => (
            <div key={tactic}>
              <p className="text-xs font-medium uppercase text-muted-foreground">{tactic.replace(/-/g, " ")}</p>
              <div className="mt-1 flex flex-wrap gap-1">
                {techs.map((t) => (
                  <span
                    key={t.id}
                    title={`${t.name || t.id}${t.executed ? ` · ran ${t.count}×` : t.planned ? " · planned" : ""}`}
                    className="rounded px-1.5 py-0.5 font-mono text-xs"
                    style={cellStyle(t)}
                  >
                    {t.id}
                  </span>
                ))}
              </div>
            </div>
          ))}
        </div>
        <Button onClick={download}>Download Navigator layer</Button>
        {error && <p className="text-sm text-destructive">{error}</p>}
      </CardContent>
    </Card>
  );
}

function cellStyle(t: CoverageTechnique): CSSProperties {
  if (t.executed) return { background: "var(--text-success, #8ec843)", color: "#0b2e13" };
  if (t.planned) return { background: "var(--text-warning, #ffe766)", color: "#3a2f00" };
  return { background: "var(--surface-2, #e5e7eb)", color: "var(--text-muted, #6b7280)" };
}
