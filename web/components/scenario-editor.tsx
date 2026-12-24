"use client";

import { type PointerEvent as ReactPointerEvent, useCallback, useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { api, type ScenarioValidation } from "@/lib/api";
import {
  type Draft,
  type DraftHost,
  emptyDraft,
  toScenario,
} from "@/lib/scenario-draft";

const DIFFICULTIES = ["beginner", "intermediate", "advanced", "expert"];

// ScenarioEditor is the visual scenario builder (Plan 23): a topology canvas of draggable hosts plus
// wizards for networks, links and objectives, validated live against the orchestrator and exported as
// scenario-format-v1 YAML. No YAML is written by hand.
export function ScenarioEditor() {
  const [draft, setDraft] = useState<Draft>(emptyDraft);
  const [selected, setSelected] = useState<string>();
  const [result, setResult] = useState<ScenarioValidation>();
  const [validating, setValidating] = useState(false);

  // Validate (debounced) whenever the draft changes.
  useEffect(() => {
    let live = true;
    const t = setTimeout(async () => {
      setValidating(true);
      try {
        const res = await api.validateScenario(await toScenario(draft));
        if (live) setResult(res);
      } catch (e) {
        if (live) setResult({ valid: false, error: e instanceof Error ? e.message : String(e) });
      } finally {
        if (live) setValidating(false);
      }
    }, 400);
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [draft]);

  const patch = useCallback((p: Partial<Draft>) => setDraft((d) => ({ ...d, ...p })), []);

  function addHost() {
    const n = draft.hosts.length + 1;
    const host: DraftHost = {
      name: `host-${n}`,
      image: "nginx:alpine",
      kind: "container",
      ports: [],
      networks: draft.networks[0] ? [draft.networks[0].name] : [],
      x: 40 + ((n * 30) % 320),
      y: 40 + ((n * 50) % 180),
    };
    patch({ hosts: [...draft.hosts, host] });
    setSelected(host.name);
  }

  function updateHost(name: string, p: Partial<DraftHost>) {
    setDraft((d) => ({ ...d, hosts: d.hosts.map((h) => (h.name === name ? { ...h, ...p } : h)) }));
  }

  function removeHost(name: string) {
    setDraft((d) => ({
      ...d,
      hosts: d.hosts.filter((h) => h.name !== name),
      links: d.links.filter((l) => l.from !== name && l.to !== name),
    }));
    if (selected === name) setSelected(undefined);
  }

  function download() {
    if (!result?.yaml) return;
    const blob = new Blob([result.yaml], { type: "application/yaml" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${draft.slug || "scenario"}.yaml`;
    a.click();
    URL.revokeObjectURL(url);
  }

  const selectedHost = draft.hosts.find((h) => h.name === selected);

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader>
          <CardTitle>Scenario details</CardTitle>
        </CardHeader>
        <CardContent className="grid gap-3 sm:grid-cols-2">
          <Field label="Slug">
            <Input value={draft.slug} onChange={(e) => patch({ slug: e.target.value })} placeholder="my-scenario" />
          </Field>
          <Field label="Name">
            <Input value={draft.name} onChange={(e) => patch({ name: e.target.value })} placeholder="My scenario" />
          </Field>
          <Field label="Difficulty">
            <select
              className="w-full rounded-md border border-input bg-background px-2 py-1 text-sm"
              value={draft.difficulty}
              onChange={(e) => patch({ difficulty: e.target.value })}
            >
              {DIFFICULTIES.map((d) => (
                <option key={d} value={d}>
                  {d}
                </option>
              ))}
            </select>
          </Field>
          <Field label="Category">
            <Input value={draft.category} onChange={(e) => patch({ category: e.target.value })} />
          </Field>
          <Field label="Duration (minutes)">
            <Input
              type="number"
              value={draft.durationMinutes}
              onChange={(e) => patch({ durationMinutes: Number(e.target.value) || 0 })}
            />
          </Field>
          <Field label="Description">
            <Input value={draft.description} onChange={(e) => patch({ description: e.target.value })} />
          </Field>
        </CardContent>
      </Card>

      <NetworksPanel draft={draft} patch={patch} />

      <Card>
        <CardHeader>
          <CardTitle>Topology</CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          <Button onClick={addHost}>Add host</Button>
          <Canvas draft={draft} selected={selected} onSelect={setSelected} onMove={updateHost} />
          {selectedHost && (
            <HostEditor
              host={selectedHost}
              networks={draft.networks.map((n) => n.name)}
              onChange={(p) => updateHost(selectedHost.name, p)}
              onRemove={() => removeHost(selectedHost.name)}
            />
          )}
        </CardContent>
      </Card>

      <LinksPanel draft={draft} patch={patch} />
      <ObjectivesWizard draft={draft} patch={patch} />

      <Card>
        <CardHeader>
          <CardTitle>Validation</CardTitle>
        </CardHeader>
        <CardContent className="space-y-2">
          {validating && <p className="text-sm text-muted-foreground">Validating…</p>}
          {result?.valid && <p className="text-sm text-[var(--text-success,inherit)]">✓ Valid scenario.</p>}
          {result?.policy && result.policy.length > 0 && (
            <ul className="space-y-1 text-xs">
              {result.policy.map((p, i) => (
                <li key={i} className={p.severity === "deny" ? "text-destructive" : "text-[var(--text-warning,#d97706)]"}>
                  {p.severity === "deny" ? "✕" : "⚠"} {p.host} ({p.image}): {p.message}
                </li>
              ))}
            </ul>
          )}
          {result && !result.valid && result.error && (
            <pre className="max-h-48 overflow-auto rounded-md bg-muted p-3 text-xs text-destructive">{result.error}</pre>
          )}
          <Button onClick={download} disabled={!result?.valid}>
            Download scenario.yaml
          </Button>
          {result?.valid && result.yaml && (
            <pre className="max-h-72 overflow-auto rounded-md bg-muted p-3 text-xs">{result.yaml}</pre>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="space-y-1">
      <Label>{label}</Label>
      {children}
    </div>
  );
}

const CANVAS_H = 240;

function Canvas({
  draft,
  selected,
  onSelect,
  onMove,
}: {
  draft: Draft;
  selected?: string;
  onSelect: (name: string) => void;
  onMove: (name: string, p: Partial<DraftHost>) => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const drag = useRef<{ name: string; dx: number; dy: number } | null>(null);

  function onPointerDown(e: ReactPointerEvent, h: DraftHost) {
    onSelect(h.name);
    const rect = ref.current?.getBoundingClientRect();
    if (!rect) return;
    drag.current = { name: h.name, dx: e.clientX - rect.left - h.x, dy: e.clientY - rect.top - h.y };
    (e.target as Element).setPointerCapture?.(e.pointerId);
  }
  function onPointerMove(e: ReactPointerEvent) {
    const d = drag.current;
    const rect = ref.current?.getBoundingClientRect();
    if (!d || !rect) return;
    const x = Math.max(0, Math.min(rect.width - 120, e.clientX - rect.left - d.dx));
    const y = Math.max(0, Math.min(CANVAS_H - 48, e.clientY - rect.top - d.dy));
    onMove(d.name, { x, y });
  }
  function endDrag() {
    drag.current = null;
  }

  const center = (h: DraftHost) => ({ x: h.x + 60, y: h.y + 24 });
  const hostByName = (name: string) => draft.hosts.find((h) => h.name === name);

  return (
    <div
      ref={ref}
      className="relative w-full overflow-hidden rounded-md border bg-[var(--surface-1,transparent)]"
      style={{ height: CANVAS_H }}
      onPointerMove={onPointerMove}
      onPointerUp={endDrag}
      onPointerLeave={endDrag}
    >
      <svg className="pointer-events-none absolute inset-0 h-full w-full">
        {draft.links.map((l, i) => {
          const members = (net: string) => draft.hosts.filter((h) => h.networks.includes(net));
          const a = members(l.from)[0];
          const b = members(l.to)[0];
          if (!a || !b) return null;
          const ca = center(a);
          const cb = center(b);
          return <line key={i} x1={ca.x} y1={ca.y} x2={cb.x} y2={cb.y} stroke="var(--border,#999)" strokeWidth={2} />;
        })}
      </svg>
      {draft.hosts.length === 0 && (
        <p className="absolute left-3 top-3 text-sm text-muted-foreground">Add a host to start building the topology.</p>
      )}
      {draft.hosts.map((h) => (
        <button
          key={h.name}
          type="button"
          onPointerDown={(e) => onPointerDown(e, h)}
          className={`absolute w-[120px] cursor-move rounded-md border px-2 py-1 text-left text-xs shadow-sm ${
            selected === h.name ? "border-primary bg-primary/10" : "border-input bg-background"
          }`}
          style={{ left: h.x, top: h.y, touchAction: "none" }}
        >
          <span className="block truncate font-medium">{h.name}</span>
          <span className="block truncate text-muted-foreground">{h.networks.join(", ") || "no network"}</span>
        </button>
      ))}
      {/* referenced so lint keeps the helper when links are empty */}
      <span className="hidden">{draft.links.length ? hostByName(draft.links[0].from)?.name : ""}</span>
    </div>
  );
}

function HostEditor({
  host,
  networks,
  onChange,
  onRemove,
}: {
  host: DraftHost;
  networks: string[];
  onChange: (p: Partial<DraftHost>) => void;
  onRemove: () => void;
}) {
  const portsText = host.ports.map((p) => `${p.name}:${p.port}`).join(", ");
  function setPorts(text: string) {
    const ports = text
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean)
      .map((s) => {
        const [name, port] = s.split(":");
        return { name: (name || "").trim(), port: Number((port || "").trim()) || 0 };
      });
    onChange({ ports });
  }
  return (
    <div className="grid gap-3 rounded-md border p-3 sm:grid-cols-2">
      <Field label="Host name">
        <Input value={host.name} onChange={(e) => onChange({ name: e.target.value })} />
      </Field>
      <Field label="Image">
        <Input value={host.image} onChange={(e) => onChange({ image: e.target.value })} />
      </Field>
      <Field label="Kind">
        <select
          className="w-full rounded-md border border-input bg-background px-2 py-1 text-sm"
          value={host.kind}
          onChange={(e) => onChange({ kind: e.target.value === "vm" ? "vm" : "container" })}
        >
          <option value="container">container</option>
          <option value="vm">vm</option>
        </select>
      </Field>
      <Field label="Ports (name:port, comma-separated)">
        <Input value={portsText} onChange={(e) => setPorts(e.target.value)} placeholder="http:80, ssh:22" />
      </Field>
      <div className="sm:col-span-2">
        <Label>Networks</Label>
        <div className="mt-1 flex flex-wrap gap-2">
          {networks.length === 0 && <span className="text-sm text-muted-foreground">Add a network first.</span>}
          {networks.map((n) => (
            <label key={n} className="flex items-center gap-1 text-sm">
              <input
                type="checkbox"
                checked={host.networks.includes(n)}
                onChange={(e) =>
                  onChange({
                    networks: e.target.checked ? [...host.networks, n] : host.networks.filter((x) => x !== n),
                  })
                }
              />
              {n}
            </label>
          ))}
        </div>
      </div>
      <div className="sm:col-span-2">
        <Button variant="ghost" size="sm" onClick={onRemove}>
          Remove host
        </Button>
      </div>
    </div>
  );
}

function NetworksPanel({ draft, patch }: { draft: Draft; patch: (p: Partial<Draft>) => void }) {
  const [name, setName] = useState("");
  const [cidr, setCidr] = useState("");
  return (
    <Card>
      <CardHeader>
        <CardTitle>Networks (segments)</CardTitle>
      </CardHeader>
      <CardContent className="space-y-2">
        <div className="flex flex-wrap items-end gap-2">
          <Input className="max-w-[160px]" placeholder="name (e.g. dmz)" value={name} onChange={(e) => setName(e.target.value)} />
          <Input className="max-w-[180px]" placeholder="cidr (optional)" value={cidr} onChange={(e) => setCidr(e.target.value)} />
          <Button
            onClick={() => {
              if (!name.trim()) return;
              patch({ networks: [...draft.networks, { name: name.trim(), cidr: cidr.trim() || undefined }] });
              setName("");
              setCidr("");
            }}
          >
            Add network
          </Button>
        </div>
        <ul className="flex flex-wrap gap-2 text-sm">
          {draft.networks.map((n) => (
            <li key={n.name} className="flex items-center gap-1 rounded-md border px-2 py-0.5">
              {n.name}
              {n.cidr ? ` (${n.cidr})` : ""}
              <button
                type="button"
                className="text-muted-foreground hover:text-destructive"
                onClick={() => patch({ networks: draft.networks.filter((x) => x.name !== n.name) })}
              >
                ×
              </button>
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  );
}

function LinksPanel({ draft, patch }: { draft: Draft; patch: (p: Partial<Draft>) => void }) {
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [ports, setPorts] = useState("");
  const names = draft.networks.map((n) => n.name);
  return (
    <Card>
      <CardHeader>
        <CardTitle>Links (allowed between segments)</CardTitle>
      </CardHeader>
      <CardContent className="space-y-2">
        <div className="flex flex-wrap items-end gap-2">
          <select className="rounded-md border border-input bg-background px-2 py-1 text-sm" value={from} onChange={(e) => setFrom(e.target.value)}>
            <option value="">from…</option>
            {names.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
          <select className="rounded-md border border-input bg-background px-2 py-1 text-sm" value={to} onChange={(e) => setTo(e.target.value)}>
            <option value="">to…</option>
            {names.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
          <Input className="max-w-[160px]" placeholder="ports (80, 443)" value={ports} onChange={(e) => setPorts(e.target.value)} />
          <Button
            onClick={() => {
              if (!from || !to) return;
              const ps = ports
                .split(",")
                .map((s) => Number(s.trim()))
                .filter((n) => n > 0);
              patch({ links: [...draft.links, { from, to, ports: ps }] });
              setFrom("");
              setTo("");
              setPorts("");
            }}
          >
            Add link
          </Button>
        </div>
        <ul className="space-y-1 text-sm">
          {draft.links.map((l, i) => (
            <li key={i} className="flex items-center gap-2">
              <span className="font-mono">
                {l.from} → {l.to} [{l.ports.join(", ")}]
              </span>
              <button
                type="button"
                className="text-muted-foreground hover:text-destructive"
                onClick={() => patch({ links: draft.links.filter((_, j) => j !== i) })}
              >
                ×
              </button>
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  );
}

type WizardKind = "capture-flag" | "detect-technique";

function ObjectivesWizard({ draft, patch }: { draft: Draft; patch: (p: Partial<Draft>) => void }) {
  const [kind, setKind] = useState<WizardKind>("capture-flag");
  const [id, setId] = useState("");
  const [description, setDescription] = useState("");
  const [points, setPoints] = useState(100);
  const [flag, setFlag] = useState("");
  const [host, setHost] = useState("");
  const [technique, setTechnique] = useState("");

  function add() {
    if (!id.trim() || !description.trim()) return;
    const objective = { id: id.trim(), description: description.trim(), points };
    if (kind === "capture-flag") {
      if (!flag.trim()) return;
      patch({
        objectives: [...draft.objectives, objective],
        flags: [...draft.flags, { id: `flag-${id.trim()}`, objective: id.trim(), host: host || undefined, plaintext: flag.trim() }],
      });
    } else {
      if (!technique.trim()) return;
      patch({
        objectives: [...draft.objectives, objective],
        mitreTechniques: Array.from(new Set([...draft.mitreTechniques, technique.trim()])),
      });
    }
    setId("");
    setDescription("");
    setFlag("");
    setTechnique("");
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Objectives</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex gap-2 text-sm">
          <label className="flex items-center gap-1">
            <input type="radio" checked={kind === "capture-flag"} onChange={() => setKind("capture-flag")} />
            Capture the flag
          </label>
          <label className="flex items-center gap-1">
            <input type="radio" checked={kind === "detect-technique"} onChange={() => setKind("detect-technique")} />
            Detect technique
          </label>
        </div>
        <div className="grid gap-2 sm:grid-cols-2">
          <Input placeholder="objective id (e.g. sqli)" value={id} onChange={(e) => setId(e.target.value)} />
          <Input type="number" placeholder="points" value={points} onChange={(e) => setPoints(Number(e.target.value) || 0)} />
          <Input className="sm:col-span-2" placeholder="description" value={description} onChange={(e) => setDescription(e.target.value)} />
          {kind === "capture-flag" ? (
            <>
              <Input placeholder="flag text (hashed on export)" value={flag} onChange={(e) => setFlag(e.target.value)} />
              <select className="rounded-md border border-input bg-background px-2 py-1 text-sm" value={host} onChange={(e) => setHost(e.target.value)}>
                <option value="">host (optional)…</option>
                {draft.hosts.map((h) => (
                  <option key={h.name} value={h.name}>
                    {h.name}
                  </option>
                ))}
              </select>
            </>
          ) : (
            <Input placeholder="technique (e.g. T1059)" value={technique} onChange={(e) => setTechnique(e.target.value)} />
          )}
        </div>
        <Button onClick={add}>Add objective</Button>
        <ul className="space-y-1 text-sm">
          {draft.objectives.map((o, i) => (
            <li key={o.id} className="flex items-center gap-2">
              <span>
                <span className="font-mono">{o.id}</span> · {o.description} · {o.points} pts
              </span>
              <button
                type="button"
                className="text-muted-foreground hover:text-destructive"
                onClick={() =>
                  patch({
                    objectives: draft.objectives.filter((_, j) => j !== i),
                    flags: draft.flags.filter((f) => f.objective !== o.id),
                  })
                }
              >
                ×
              </button>
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  );
}
