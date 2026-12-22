import Link from "next/link";

import { buttonVariants } from "@/components/ui/button";
import type { Run } from "@/lib/api";

/** Tells a trainee how to reach the services in their range. */
export function AccessInfo({ run, vmHosts = [] }: { run: Run; vmHosts?: string[] }) {
  if (run.status !== "running") {
    return <p className="text-sm text-muted-foreground">Access details appear once the range is running.</p>;
  }
  const terminal = (
    <div className="flex flex-wrap gap-2">
      <Link href={`/terminal/?run=${run.id}`} className={buttonVariants({ variant: "outline", size: "sm" })}>
        Open terminal
      </Link>
      {vmHosts.map((h) => (
        <Link
          key={h}
          href={`/console/?run=${run.id}&host=${encodeURIComponent(h)}`}
          className={buttonVariants({ variant: "outline", size: "sm" })}
        >
          Console: {h}
        </Link>
      ))}
    </div>
  );
  if (run.access && run.access.length > 0) {
    return (
      <div className="space-y-3">
      {terminal}
      <ul className="space-y-2" data-testid="access-list">
        {run.access.map((a) => (
          <li key={`${a.host}-${a.port}`} className="text-sm">
            <span className="font-medium">{a.host}</span>{" "}
            <a href={a.url} target="_blank" rel="noreferrer" className="text-primary underline underline-offset-4">
              {a.url}
            </a>
          </li>
        ))}
      </ul>
      </div>
    );
  }
  return (
    <div className="space-y-2 text-sm" data-testid="access-port-forward">
      {terminal}
      <p>This range has no gateway route. Reach it with a port-forward from a machine with cluster access:</p>
      <pre className="overflow-x-auto rounded-md bg-muted p-3 font-mono text-xs">
        kubectl -n {run.cluster_namespace} port-forward svc/&lt;host&gt; 8081:80
      </pre>
    </div>
  );
}
