"use client";

import { useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { api, type AtomicList, type AtomicResult } from "@/lib/api";

// AtomicsPanel lets an instructor run an Atomic Red Team-style technique test on a range host (Plan 16).
export function AtomicsPanel({ runId }: { runId: string }) {
  const [list, setList] = useState<AtomicList>();
  const [host, setHost] = useState("");
  const [atomic, setAtomic] = useState("");
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<string>();
  const [result, setResult] = useState<AtomicResult>();

  useEffect(() => {
    let live = true;
    api
      .runAtomics(runId)
      .then((l) => {
        if (!live) return;
        setList(l);
        setHost(l.hosts[0] ?? "");
        const first = l.atomics.find((a) => a.suggested) ?? l.atomics[0];
        setAtomic(first?.id ?? "");
      })
      .catch((e) => live && setError(e instanceof Error ? e.message : String(e)));
    return () => {
      live = false;
    };
  }, [runId]);

  async function run() {
    setRunning(true);
    setError(undefined);
    setResult(undefined);
    try {
      setResult(await api.runAtomic(runId, host, atomic));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setRunning(false);
    }
  }

  if (!list) {
    return error ? <p className="text-sm text-destructive">{error}</p> : <p className="text-sm text-muted-foreground">Loading tests…</p>;
  }

  const selected = list.atomics.find((a) => a.id === atomic);
  const selectClass = "rounded-md border border-input bg-background px-2 py-1 text-sm";

  return (
    <Card>
      <CardHeader>
        <CardTitle>Atomic tests</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-sm text-muted-foreground">
          Run an ATT&amp;CK technique test on a host to produce adversary behaviour for detection exercises.
        </p>
        <div className="flex flex-wrap items-center gap-2">
          <select aria-label="Host" className={selectClass} value={host} onChange={(e) => setHost(e.target.value)}>
            {list.hosts.map((h) => (
              <option key={h} value={h}>
                {h}
              </option>
            ))}
          </select>
          <select aria-label="Technique test" className={selectClass} value={atomic} onChange={(e) => setAtomic(e.target.value)}>
            {list.atomics.map((a) => (
              <option key={a.id} value={a.id}>
                {a.technique} · {a.name}
                {a.suggested ? " ★" : ""}
              </option>
            ))}
          </select>
          <Button onClick={run} disabled={running || !host || !atomic}>
            {running ? "Running…" : "Run test"}
          </Button>
        </div>
        {selected && <p className="text-sm text-muted-foreground">{selected.description}</p>}
        {error && <p className="text-sm text-destructive">{error}</p>}
        {result && (
          <div className="space-y-1">
            <p className="text-sm">
              {result.succeeded ? "✓ ran" : "✗ did not run as expected"} on <span className="font-mono">{result.host}</span> (exit {result.exit_code}
              {result.cleaned_up ? ", cleaned up" : ""})
            </p>
            <pre className="max-h-64 overflow-auto rounded-md bg-muted p-3 text-xs">{result.output}</pre>
          </div>
        )}
      </CardContent>
    </Card>
  );
}
