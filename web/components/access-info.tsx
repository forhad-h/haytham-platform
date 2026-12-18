import type { Run } from "@/lib/api";

/** Tells a trainee how to reach the services in their range. */
export function AccessInfo({ run }: { run: Run }) {
  if (run.status !== "running") {
    return <p className="text-sm text-muted-foreground">Access details appear once the range is running.</p>;
  }
  if (run.access && run.access.length > 0) {
    return (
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
    );
  }
  return (
    <div className="space-y-2 text-sm" data-testid="access-port-forward">
      <p>This range has no gateway route. Reach it with a port-forward from a machine with cluster access:</p>
      <pre className="overflow-x-auto rounded-md bg-muted p-3 font-mono text-xs">
        kubectl -n {run.cluster_namespace} port-forward svc/&lt;host&gt; 8081:80
      </pre>
    </div>
  );
}
