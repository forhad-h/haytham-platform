// Typed client for the orchestrator API (internal/api). The UI is served by the orchestrator itself,
// so requests go to the same origin unless NEXT_PUBLIC_HAYTHAM_API points elsewhere (for `next dev`).

export type RunStatus = "pending" | "running" | "paused" | "completed" | "failed";

export interface Objective {
  id: string;
  description: string;
  points: number;
}

export interface Scenario {
  slug: string;
  name: string;
  description?: string;
  difficulty: string;
  category: string;
  duration_minutes: number;
  mitre_techniques: string[] | null;
  objectives: Objective[];
  hosts: string[];
  vm_hosts?: string[];
  networks?: string[];
  version?: string;
}

export interface ScenarioDetail extends Scenario {
  version: string;
  yaml: string;
}

export interface AccessPoint {
  host: string;
  port: string;
  url: string;
}

export interface Run {
  id: string;
  scenario_id: string;
  scenario: string;
  team_id: string;
  status: RunStatus;
  status_reason?: string;
  created_at: string;
  started_at?: string;
  ended_at?: string;
  expires_at?: string;
  score: number;
  cluster_namespace?: string;
  access?: AccessPoint[];
}

export type Role = "instructor" | "trainee";

export interface User {
  id: string;
  username: string;
  email?: string;
  display_name?: string;
  role?: Role;
  created_at: string;
}

export interface Team {
  id: string;
  name: string;
  created_at: string;
  members: User[];
}

export interface Me {
  user: User;
  role: Role;
  team_ids: string[];
  dev?: boolean;
}

export interface AuthConfig {
  auth: "none" | "oidc";
  issuer?: string;
  client_id?: string;
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

export interface Atomic {
  id: string;
  technique: string;
  name: string;
  description: string;
  elevationRequired?: boolean;
  expectFailure?: boolean;
  suggested?: boolean;
}

export interface AtomicList {
  techniques: { id: string; name: string; tactic: string }[];
  atomics: Atomic[];
  scenario_techniques: string[];
  hosts: string[];
}

export interface AtomicResult {
  atomic: string;
  technique: string;
  host: string;
  exit_code: number;
  output: string;
  succeeded: boolean;
  cleaned_up?: boolean;
}

export interface PlaybookStep {
  name: string;
  tactic: string;
  type: string;
  host?: string;
  atomic?: string;
  adversary?: string;
}

export interface Playbook {
  id: string;
  name: string;
  description: string;
  steps: PlaybookStep[];
}

export interface PlaybookStepResult {
  name: string;
  tactic: string;
  type: string;
  host?: string;
  technique?: string;
  succeeded: boolean;
  skipped?: boolean;
  summary: string;
}

export interface PlaybookResult {
  playbook: string;
  steps: PlaybookStepResult[];
  completed: boolean;
}

export interface RangeEvent {
  id: string;
  run_id: string;
  ts: string;
  source_type: string;
  source_id?: string;
  event_type: string;
  severity?: string;
  mitre_technique?: string;
  payload?: Record<string, unknown>;
  is_attacker: boolean;
  is_detected: boolean;
}

export interface ScoreComponent {
  type: string;
  description: string;
  max_points: number;
  earned_points: number;
  details?: Record<string, unknown>;
}

export interface ScoreObjective {
  id: string;
  description: string;
  points: number;
  completed: boolean;
}

export interface Score {
  score: number;
  components: ScoreComponent[];
  objectives: ScoreObjective[];
  flags_total: number;
}

export interface FlagResult {
  captured: boolean;
  objective?: string;
  already?: boolean;
  score?: number;
}

export interface CoverageTechnique {
  id: string;
  name?: string;
  tactic?: string;
  planned: boolean;
  executed: boolean;
  count: number;
}

export interface Coverage {
  techniques: CoverageTechnique[];
  planned: number;
  executed: number;
}

export interface AfterActionReport {
  run: {
    scenario: string;
    name: string;
    difficulty: string;
    category: string;
    status: string;
    team_id?: string;
    created_at: string;
    started_at?: string;
    ended_at?: string;
    duration_seconds?: number;
  };
  score?: Score;
  coverage?: Coverage;
  events?: {
    total: number;
    attacker: number;
    by_type: Record<string, number>;
    first_at?: string;
    last_at?: string;
    truncated: boolean;
  };
  sessions?: SessionSummary[];
}

export interface PolicyFinding {
  host: string;
  image: string;
  rule: string;
  message: string;
  severity: "deny" | "warn";
}

export interface ScenarioValidation {
  valid: boolean;
  error?: string;
  yaml?: string;
  slug?: string;
  policy?: PolicyFinding[];
}

export interface SessionSummary {
  id: string;
  user: string;
  role: string;
  started_at: string;
  ended_at?: string;
  bytes_in: number;
  bytes_out: number;
}

export interface SessionEvent {
  type: "start" | "input" | "output" | "resize" | "end";
  at: string;
  data?: string;
  reason?: string;
}

export interface SessionAnnotation {
  id: string;
  at_ms: number;
  text: string;
  author?: string;
  created_at: string;
}

export interface SessionRecording {
  events: SessionEvent[];
  annotations: SessionAnnotation[];
}

export const apiBase = (process.env.NEXT_PUBLIC_HAYTHAM_API ?? "").replace(/\/$/, "");

// Set by the AuthProvider once a user has signed in; requests carry the token as a bearer.
let accessToken: (() => string | undefined) | undefined;
export function setAccessToken(get: (() => string | undefined) | undefined) {
  accessToken = get;
}

/** WebSocket URL of a VM host's VNC console, proxied by the orchestrator. */
export function consoleSocket(runId: string, host: string): { url: string; protocols: string[] } {
  const origin = apiBase || window.location.origin;
  const url =
    origin.replace(/^http/, "ws") + `/v1/runs/${encodeURIComponent(runId)}/hosts/${encodeURIComponent(host)}/vnc`;
  const token = accessToken?.();
  return { url, protocols: ["haytham.vnc.v1", ...(token ? [`bearer.${token}`] : [])] };
}

/** WebSocket URL of a run's terminal; the token travels as a subprotocol, never in the URL. */
export function terminalSocket(runId: string): { url: string; protocols: string[] } {
  const origin = apiBase || window.location.origin;
  const url = origin.replace(/^http/, "ws") + `/v1/runs/${encodeURIComponent(runId)}/terminal`;
  const token = accessToken?.();
  return { url, protocols: ["haytham.terminal.v1", ...(token ? [`bearer.${token}`] : [])] };
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const token = accessToken?.();
  const res = await fetch(apiBase + path, {
    ...init,
    headers: {
      Accept: "application/json",
      ...(init?.body ? { "Content-Type": "application/json" } : {}),
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...init?.headers,
    },
    cache: "no-store",
  });
  const text = await res.text();
  const body = text ? JSON.parse(text) : {};
  if (!res.ok) {
    throw new ApiError(res.status, body.error ?? `${res.status} ${res.statusText}`);
  }
  return body as T;
}

export const api = {
  config: () => request<AuthConfig>("/v1/config"),
  me: () => request<Me>("/v1/me"),
  teams: () => request<{ teams: Team[] }>("/v1/teams").then((b) => b.teams),
  createTeam: (name: string) => request<Team>("/v1/teams", { method: "POST", body: JSON.stringify({ name }) }),
  addMember: (team: string, username: string) =>
    request<Team>(`/v1/teams/${encodeURIComponent(team)}/members`, {
      method: "POST",
      body: JSON.stringify({ username }),
    }),
  removeMember: (team: string, user: string) =>
    request<void>(`/v1/teams/${encodeURIComponent(team)}/members/${encodeURIComponent(user)}`, { method: "DELETE" }),
  scenarios: () => request<{ scenarios: Scenario[] }>("/v1/scenarios").then((b) => b.scenarios),
  scenario: (slug: string) => request<ScenarioDetail>(`/v1/scenarios/${encodeURIComponent(slug)}`),
  runs: (teamId?: string) =>
    request<{ runs: Run[] }>("/v1/runs" + (teamId ? `?team_id=${encodeURIComponent(teamId)}` : "")).then((b) => b.runs),
  run: (id: string) => request<Run>(`/v1/runs/${encodeURIComponent(id)}`),
  launch: (scenario: string, teamId: string) =>
    request<Run>("/v1/runs", { method: "POST", body: JSON.stringify({ scenario, team_id: teamId }) }),
  teardown: (id: string) => request<Run>(`/v1/runs/${encodeURIComponent(id)}`, { method: "DELETE" }),
  pause: (id: string) => request<Run>(`/v1/runs/${encodeURIComponent(id)}/pause`, { method: "POST" }),
  resume: (id: string) => request<Run>(`/v1/runs/${encodeURIComponent(id)}/resume`, { method: "POST" }),
  runAtomics: (id: string) => request<AtomicList>(`/v1/runs/${encodeURIComponent(id)}/atomics`),
  runAtomic: (id: string, host: string, atomic: string) =>
    request<AtomicResult>(`/v1/runs/${encodeURIComponent(id)}/atomics`, {
      method: "POST",
      body: JSON.stringify({ host, atomic }),
    }),
  playbooks: () => request<{ playbooks: Playbook[] }>("/v1/playbooks").then((b) => b.playbooks),
  runPlaybook: (id: string, playbook: string) =>
    request<PlaybookResult>(`/v1/runs/${encodeURIComponent(id)}/playbooks`, {
      method: "POST",
      body: JSON.stringify({ playbook }),
    }),
  events: (id: string, opts?: { type?: string; attacker?: boolean; limit?: number }) => {
    const q = new URLSearchParams();
    if (opts?.type) q.set("type", opts.type);
    if (opts?.attacker !== undefined) q.set("attacker", String(opts.attacker));
    if (opts?.limit) q.set("limit", String(opts.limit));
    const qs = q.toString();
    return request<{ events: RangeEvent[] }>(
      `/v1/runs/${encodeURIComponent(id)}/events${qs ? `?${qs}` : ""}`,
    ).then((b) => b.events);
  },
  collect: (id: string, hosts?: string[]) =>
    request<{ collected: Record<string, number> }>(`/v1/runs/${encodeURIComponent(id)}/collect`, {
      method: "POST",
      body: JSON.stringify({ hosts: hosts ?? [] }),
    }),
  score: (id: string) => request<Score>(`/v1/runs/${encodeURIComponent(id)}/score`),
  submitFlag: (id: string, flag: string) =>
    request<FlagResult>(`/v1/runs/${encodeURIComponent(id)}/flags`, {
      method: "POST",
      body: JSON.stringify({ flag }),
    }),
  coverage: (id: string) => request<Coverage>(`/v1/runs/${encodeURIComponent(id)}/coverage`),
  coverageNavigator: (id: string) =>
    request<Record<string, unknown>>(`/v1/runs/${encodeURIComponent(id)}/coverage/navigator`),
  validateScenario: (scenario: Record<string, unknown>) =>
    request<ScenarioValidation>("/v1/scenarios/validate", { method: "POST", body: JSON.stringify(scenario) }),
  report: (runId: string) => request<AfterActionReport>(`/v1/runs/${encodeURIComponent(runId)}/report`),
  sessions: (runId: string) =>
    request<{ sessions: SessionSummary[] }>(`/v1/runs/${encodeURIComponent(runId)}/sessions`).then((b) => b.sessions),
  session: (runId: string, sessionId: string) =>
    request<SessionRecording>(`/v1/runs/${encodeURIComponent(runId)}/sessions/${encodeURIComponent(sessionId)}`),
  annotateSession: (runId: string, sessionId: string, atMs: number, text: string) =>
    request<SessionAnnotation>(
      `/v1/runs/${encodeURIComponent(runId)}/sessions/${encodeURIComponent(sessionId)}/annotations`,
      { method: "POST", body: JSON.stringify({ at_ms: atMs, text }) },
    ),
};

/** Runs that still hold (or are about to hold) a range. */
export const isActive = (r: Run) => r.status === "pending" || r.status === "running" || r.status === "paused";
