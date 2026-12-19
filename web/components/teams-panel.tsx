"use client";

import { useState } from "react";
import { UserPlus, X } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { api, type Team } from "@/lib/api";

/** Instructor view of teams: create one, add trainees by username, remove them. */
export function TeamsPanel({ teams, reload }: { teams: Team[] | undefined; reload: () => Promise<void> }) {
  const [name, setName] = useState("");
  const [member, setMember] = useState<Record<string, string>>({});
  const [error, setError] = useState<string>();

  async function act(f: () => Promise<unknown>) {
    setError(undefined);
    try {
      await f();
      await reload();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  return (
    <section className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h2 className="text-2xl font-bold tracking-tight">Teams</h2>
          <p className="text-muted-foreground">Add trainees by their username; they can sign in before or after.</p>
        </div>
        <form
          className="flex items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            void act(async () => {
              await api.createTeam(name.trim());
              setName("");
            });
          }}
        >
          <div className="space-y-1.5">
            <Label htmlFor="team-name">New team</Label>
            <Input id="team-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="red-1" />
          </div>
          <Button type="submit" disabled={!name.trim()}>
            Create team
          </Button>
        </form>
      </div>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
        {teams?.map((t) => (
          <Card key={t.id} data-testid={`team-${t.name}`}>
            <CardHeader>
              <CardTitle>{t.name}</CardTitle>
              <CardDescription className="font-mono text-xs">{t.id}</CardDescription>
            </CardHeader>
            <CardContent className="space-y-3">
              <div className="flex flex-wrap gap-2">
                {t.members.length === 0 && <span className="text-sm text-muted-foreground">No members yet.</span>}
                {t.members.map((m) => (
                  <Badge key={m.id} variant="secondary" className="gap-1">
                    {m.username}
                    <button
                      type="button"
                      aria-label={`Remove ${m.username}`}
                      onClick={() => act(() => api.removeMember(t.id, m.id))}
                    >
                      <X className="h-3 w-3" aria-hidden />
                    </button>
                  </Badge>
                ))}
              </div>
              <form
                className="flex gap-2"
                onSubmit={(e) => {
                  e.preventDefault();
                  const username = (member[t.id] ?? "").trim();
                  void act(async () => {
                    await api.addMember(t.id, username);
                    setMember((m) => ({ ...m, [t.id]: "" }));
                  });
                }}
              >
                <Input
                  aria-label={`Add member to ${t.name}`}
                  placeholder="username"
                  value={member[t.id] ?? ""}
                  onChange={(e) => setMember((m) => ({ ...m, [t.id]: e.target.value }))}
                />
                <Button type="submit" variant="outline" disabled={!(member[t.id] ?? "").trim()}>
                  <UserPlus className="h-4 w-4" aria-hidden />
                  Add
                </Button>
              </form>
            </CardContent>
          </Card>
        ))}
      </div>
    </section>
  );
}
