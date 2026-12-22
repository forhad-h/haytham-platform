"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { Suspense } from "react";

import { VNCConsole } from "@/components/vnc-console";

function ConsoleView() {
  const params = useSearchParams();
  const run = params.get("run") ?? "";
  const host = params.get("host") ?? "";
  if (!run || !host) return <p>No VM selected.</p>;
  return (
    <div className="space-y-4">
      <Link href={`/run/?id=${run}`} className="text-sm text-muted-foreground hover:text-foreground">
        ← Back to the run
      </Link>
      <h1 className="text-2xl font-bold">Console: {host}</h1>
      <VNCConsole runId={run} host={host} />
    </div>
  );
}

export default function ConsolePage() {
  return (
    <Suspense fallback={<p className="text-muted-foreground">Loading…</p>}>
      <ConsoleView />
    </Suspense>
  );
}
