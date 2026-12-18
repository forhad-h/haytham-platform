import { Badge } from "@/components/ui/badge";
import type { RunStatus } from "@/lib/api";

const variants: Record<RunStatus, "secondary" | "success" | "warning" | "destructive" | "outline"> = {
  pending: "warning",
  running: "success",
  paused: "secondary",
  completed: "outline",
  failed: "destructive",
};

export function RunStatusBadge({ status }: { status: RunStatus }) {
  return (
    <Badge variant={variants[status]} data-testid="run-status">
      {status}
    </Badge>
  );
}
