"use client";

import { useCallback, useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { api, apiBase, type AfterActionReport as Report } from "@/lib/api";

// AfterActionReportPanel assembles a run's score, ATT&CK coverage, activity and recorded sessions into a
// printable after-action report (Plan 26). Print to PDF uses the browser's own print dialog, so no
// server-side PDF toolchain is needed.
export function AfterActionReportPanel({ runId }: { runId: string }) {
  const [report, setReport] = useState<Report>();
  const [error, setError] = useState<string>();

  const load = useCallback(async () => {
    try {
      setReport(await api.report(runId));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, [runId]);

  useEffect(() => {
    void load();
  }, [load]);

  const dur = report?.run.duration_seconds;
  const durText = dur ? `${Math.floor(dur / 60)}m ${dur % 60}s` : "—";

  return (
    <Card className="print:border-0 print:shadow-none">
      <CardHeader className="flex flex-row items-center justify-between">
        <CardTitle>After-action report</CardTitle>
        <div className="flex gap-2 print:hidden">
          <Button size="sm" variant="ghost" onClick={() => void load()}>
            Refresh
          </Button>
          <a
            href={`${apiBase}/v1/runs/${encodeURIComponent(runId)}/report?format=md`}
            className="inline-flex items-center rounded-md px-2 py-1 text-sm text-muted-foreground hover:text-foreground"
          >
            Download .md
          </a>
          <Button size="sm" onClick={() => window.print()} disabled={!report}>
            Print / PDF
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-4 text-sm">
        {error && <p className="text-destructive">{error}</p>}
        {report && (
          <>
            <section>
              <h3 className="font-medium">{report.run.name}</h3>
              <p className="text-muted-foreground">
                {report.run.difficulty} · {report.run.category} · status {report.run.status} · duration {durText}
              </p>
            </section>

            {report.score && (
              <section>
                <h4 className="font-medium">Score: {report.score.score}</h4>
                <ul className="mt-1 space-y-0.5">
                  {report.score.components.map((c, i) => (
                    <li key={i} className="flex justify-between">
                      <span className="text-muted-foreground">{c.description}</span>
                      <span className="font-mono">
                        {c.earned_points} / {c.max_points}
                      </span>
                    </li>
                  ))}
                </ul>
                <p className="mt-1 text-muted-foreground">
                  Flags captured: {report.score.objectives.filter((o) => o.completed).length} / {report.score.flags_total}
                </p>
              </section>
            )}

            {report.coverage && (
              <section>
                <h4 className="font-medium">
                  ATT&amp;CK coverage: {report.coverage.executed} / {report.coverage.planned} planned techniques executed
                </h4>
              </section>
            )}

            {report.events && (
              <section>
                <h4 className="font-medium">Activity</h4>
                <p className="text-muted-foreground">
                  {report.events.total} events{report.events.truncated ? "+" : ""} · {report.events.attacker} from attackers
                </p>
                <ul className="mt-1 flex flex-wrap gap-x-4">
                  {Object.entries(report.events.by_type).map(([k, v]) => (
                    <li key={k} className="text-muted-foreground">
                      {k}: <span className="font-mono text-foreground">{v}</span>
                    </li>
                  ))}
                </ul>
              </section>
            )}

            {report.sessions && report.sessions.length > 0 && (
              <section>
                <h4 className="font-medium">Recorded sessions ({report.sessions.length})</h4>
                <ul className="mt-1 space-y-0.5">
                  {report.sessions.map((s) => (
                    <li key={s.id} className="text-muted-foreground">
                      {s.user} ({s.role}) — {new Date(s.started_at).toLocaleString()}
                    </li>
                  ))}
                </ul>
              </section>
            )}
          </>
        )}
      </CardContent>
    </Card>
  );
}
