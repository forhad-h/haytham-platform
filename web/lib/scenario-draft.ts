// Scenario draft model for the visual editor (Plan 23). The editor works in this shape and serialises it
// to the scenario format v1 the orchestrator validates; the instructor never writes YAML.

export type HostKind = "container" | "vm";

export interface DraftPort {
  name: string;
  port: number;
}

export interface DraftHost {
  name: string;
  image: string;
  kind: HostKind;
  ports: DraftPort[];
  networks: string[];
  // Canvas position (editor-only; not part of the scenario).
  x: number;
  y: number;
}

export interface DraftNetwork {
  name: string;
  cidr?: string;
}

export interface DraftLink {
  from: string;
  to: string;
  ports: number[];
}

export interface DraftObjective {
  id: string;
  description: string;
  points: number;
}

// A flag the editor holds as plaintext; it is hashed to a SHA-256 digest on serialise so the plaintext
// never leaves the browser.
export interface DraftFlag {
  id: string;
  objective: string;
  host?: string;
  plaintext: string;
}

export interface Draft {
  slug: string;
  name: string;
  description: string;
  difficulty: string;
  category: string;
  durationMinutes: number;
  mitreTechniques: string[];
  networks: DraftNetwork[];
  hosts: DraftHost[];
  links: DraftLink[];
  objectives: DraftObjective[];
  flags: DraftFlag[];
}

export function emptyDraft(): Draft {
  return {
    slug: "",
    name: "",
    description: "",
    difficulty: "beginner",
    category: "ctf",
    durationMinutes: 60,
    mitreTechniques: [],
    networks: [],
    hosts: [],
    links: [],
    objectives: [],
    flags: [],
  };
}

async function sha256Hex(text: string): Promise<string> {
  const data = new TextEncoder().encode(text);
  const digest = await crypto.subtle.digest("SHA-256", data);
  return Array.from(new Uint8Array(digest))
    .map((b) => b.toString(16).padStart(2, "0"))
    .join("");
}

// toScenario builds the scenario-format-v1 object the validate endpoint expects. Flags are hashed and
// editor-only fields (canvas coordinates) are dropped. Empty collections are omitted.
export async function toScenario(d: Draft): Promise<Record<string, unknown>> {
  const sc: Record<string, unknown> = {
    apiVersion: "haytham.dev/v1",
    slug: d.slug,
    name: d.name,
    difficulty: d.difficulty,
    category: d.category,
    durationMinutes: d.durationMinutes,
    objectives: d.objectives.map((o) => ({ id: o.id, description: o.description, points: o.points })),
    hosts: d.hosts.map((h) => ({
      name: h.name,
      image: h.image,
      ...(h.kind === "vm" ? { kind: "vm" } : {}),
      ...(h.ports.length ? { ports: h.ports.map((p) => ({ name: p.name, port: p.port })) } : {}),
      ...(h.networks.length ? { networks: h.networks } : {}),
    })),
  };
  if (d.description.trim()) sc.description = d.description;
  if (d.mitreTechniques.length) sc.mitreTechniques = d.mitreTechniques;
  if (d.networks.length) {
    sc.networks = d.networks.map((n) => ({ name: n.name, ...(n.cidr ? { cidr: n.cidr } : {}) }));
  }
  if (d.links.length) {
    sc.links = d.links.map((l) => ({ from: l.from, to: l.to, ports: l.ports }));
  }
  if (d.flags.length) {
    sc.flags = await Promise.all(
      d.flags.map(async (f) => ({
        id: f.id,
        objective: f.objective,
        ...(f.host ? { host: f.host } : {}),
        sha256: await sha256Hex(f.plaintext),
      })),
    );
  }
  return sc;
}
