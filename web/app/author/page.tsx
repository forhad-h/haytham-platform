"use client";

import { ScenarioEditor } from "@/components/scenario-editor";
import { useMe } from "@/lib/auth";

// The visual scenario editor (Plan 23), for instructors. Trainees are shown nothing to author.
export default function AuthorPage() {
  const me = useMe();
  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-3xl font-bold tracking-tight">Scenario editor</h1>
        <p className="text-muted-foreground">
          Build a range visually and export it as a scenario file. No YAML by hand.
        </p>
      </div>
      {me.role === "instructor" ? (
        <ScenarioEditor />
      ) : (
        <p className="text-muted-foreground">Only instructors can author scenarios.</p>
      )}
    </div>
  );
}
