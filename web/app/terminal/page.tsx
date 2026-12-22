"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { Suspense } from "react";

import { WebTerminal } from "@/components/web-terminal";

function TerminalView() {
  const run = useSearchParams().get("run") ?? "";
  if (!run) return <p>No run selected.</p>;
  return (
    <div className="space-y-4">
      <Link href={`/run/?id=${run}`} className="text-sm text-muted-foreground hover:text-foreground">
        ← Back to the run
      </Link>
      <h1 className="text-2xl font-bold">Attacker box</h1>
      <WebTerminal runId={run} />
    </div>
  );
}

export default function TerminalPage() {
  return (
    <Suspense fallback={<p className="text-muted-foreground">Loading…</p>}>
      <TerminalView />
    </Suspense>
  );
}
