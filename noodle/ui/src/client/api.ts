import type {
  Snapshot,
  EventLine,
  ControlCommand,
  ControlAck,
  ConfigDefaults,
  ModelAssignmentStatus,
  ModelAssignmentUpdate,
  ModelRole,
  GitHubPermission,
  GitHubRepository,
  RepositorySelectionChange,
  RepositoryRescanResult,
  RepositorySettings,
  DiffResponse,
} from "./types";

// Typed wrapper around res.json(). The Go API server is same-origin and
// its JSON shapes are defined alongside the Go structs, so the cast is
// an earned boundary assertion rather than a blind trust of unknown data.
async function jsonBody<T>(res: Response): Promise<T> {
  return (await res.json()) as T;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isGitHubPermission(value: unknown): value is GitHubPermission {
  return value === "WRITE" || value === "MAINTAIN" || value === "ADMIN";
}

function isRepositoryName(value: unknown): value is string {
  return typeof value === "string" && /^[a-zA-Z0-9_.-]+\/[a-zA-Z0-9_.-]+$/.test(value);
}

function isGitHubRepository(value: unknown): value is GitHubRepository {
  return isRecord(value) && isRepositoryName(value.name) && isGitHubPermission(value.permission);
}

function isRepositoryNameArray(value: unknown): value is string[] {
  return Array.isArray(value) && value.every((item): item is string => isRepositoryName(item));
}

function isGitHubRepositoryArray(value: unknown): value is GitHubRepository[] {
  return (
    Array.isArray(value) &&
    value.every((item): item is GitHubRepository => isGitHubRepository(item))
  );
}

function parseRepositorySettings(value: unknown): RepositorySettings {
  if (
    !isRecord(value) ||
    !isGitHubRepositoryArray(value.issue_sources) ||
    !isRepositoryNameArray(value.excluded_project_repositories) ||
    !isRepositoryNameArray(value.project_repositories)
  ) {
    throw new Error("repository settings response is invalid");
  }
  return {
    issue_sources: value.issue_sources,
    excluded_project_repositories: value.excluded_project_repositories,
    project_repositories: value.project_repositories,
  };
}

function parseRepositoryRescanResult(value: unknown): RepositoryRescanResult {
  if (
    !isRecord(value) ||
    !isRepositoryName(value.repository) ||
    typeof value.completed_markers_cleared !== "number" ||
    !Number.isInteger(value.completed_markers_cleared) ||
    value.completed_markers_cleared < 0
  ) {
    throw new Error("repository rescan response is invalid");
  }
  return {
    repository: value.repository,
    completed_markers_cleared: value.completed_markers_cleared,
  };
}

// Go nil slices marshal to null. Normalize at the boundary so downstream
// code never sees null where it expects [].
export function normalizeSnapshot(raw: Snapshot): Snapshot {
  return {
    ...raw,
    sessions: raw.sessions ?? [],
    active: raw.active ?? [],
    recent: raw.recent ?? [],
    orders: (raw.orders ?? []).map((order) => normalizeOrder(order)),
    active_order_ids: raw.active_order_ids ?? [],
    action_needed: raw.action_needed ?? [],
    events_by_session: raw.events_by_session ?? {},
    feed_events: raw.feed_events ?? [],
    pending_reviews: raw.pending_reviews ?? [],
    warnings: raw.warnings ?? [],
  };
}

function normalizeOrder(order: Snapshot["orders"][number]): Snapshot["orders"][number] {
  return {
    ...order,
    stages: order.stages ?? [],
    plan: order.plan ?? [],
  };
}

export async function fetchSnapshot(signal?: AbortSignal): Promise<Snapshot> {
  const res = await fetch("/api/snapshot", { signal });
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`fetchSnapshot: ${res.status}${body ? ` — ${body.trim()}` : ""}`);
  }
  return normalizeSnapshot(await jsonBody<Snapshot>(res));
}

export async function fetchSessionEvents(
  sessionId: string,
  after?: string,
  signal?: AbortSignal,
): Promise<EventLine[]> {
  const params = new URLSearchParams();
  if (after) {
    params.set("after", after);
  }
  const qs = params.toString();
  const url = `/api/sessions/${encodeURIComponent(sessionId)}/events${qs ? `?${qs}` : ""}`;
  const res = await fetch(url, { signal });
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`fetchSessionEvents: ${res.status}${body ? ` — ${body.trim()}` : ""}`);
  }
  return jsonBody<EventLine[]>(res);
}

export async function sendControl(cmd: ControlCommand): Promise<ControlAck> {
  const res = await fetch("/api/control", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(cmd),
  });
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`sendControl: ${res.status}${body ? ` — ${body.trim()}` : ""}`);
  }
  return jsonBody<ControlAck>(res);
}

export async function fetchConfig(): Promise<ConfigDefaults> {
  const res = await fetch("/api/config");
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`fetchConfig: ${res.status}${body ? ` — ${body.trim()}` : ""}`);
  }
  return jsonBody<ConfigDefaults>(res);
}

export async function updateModelAssignment(
  role: ModelRole,
  update: ModelAssignmentUpdate,
): Promise<ModelAssignmentStatus[]> {
  const res = await fetch(`/api/config/models/${encodeURIComponent(role)}`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(update),
  });
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`updateModelAssignment: ${res.status}${body ? ` — ${body.trim()}` : ""}`);
  }
  return jsonBody<ModelAssignmentStatus[]>(res);
}

export async function addModelAgent(): Promise<ModelAssignmentStatus[]> {
  const res = await fetch("/api/config/models", { method: "POST" });
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`addModelAgent: ${res.status}${body ? ` — ${body.trim()}` : ""}`);
  }
  return jsonBody<ModelAssignmentStatus[]>(res);
}

export async function removeModelAgent(role: ModelRole): Promise<ModelAssignmentStatus[]> {
  const res = await fetch(`/api/config/models/${encodeURIComponent(role)}`, {
    method: "DELETE",
  });
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`removeModelAgent: ${res.status}${body ? ` — ${body.trim()}` : ""}`);
  }
  return jsonBody<ModelAssignmentStatus[]>(res);
}

export async function fetchRepositories(): Promise<RepositorySettings> {
  const res = await fetch("/api/repositories");
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`fetchRepositories: ${res.status}${body ? ` — ${body.trim()}` : ""}`);
  }
  const body: unknown = await res.json();
  return parseRepositorySettings(body);
}

export async function setRepositorySelection(
  change: RepositorySelectionChange,
): Promise<RepositorySettings> {
  const res = await fetch("/api/repositories", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(change),
  });
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`setRepositorySelection: ${res.status}${body ? ` — ${body.trim()}` : ""}`);
  }
  const body: unknown = await res.json();
  return parseRepositorySettings(body);
}

export async function rescanRepositoryIssues(repository: string): Promise<RepositoryRescanResult> {
  const res = await fetch("/api/repositories/rescan", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ repository }),
  });
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`rescanRepositoryIssues: ${res.status}${body ? ` — ${body.trim()}` : ""}`);
  }
  const body: unknown = await res.json();
  return parseRepositoryRescanResult(body);
}

export async function fetchReviewDiff(reviewId: string): Promise<DiffResponse> {
  const res = await fetch(`/api/reviews/${encodeURIComponent(reviewId)}/diff`);
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`fetchReviewDiff: ${res.status}${body ? ` — ${body.trim()}` : ""}`);
  }
  return jsonBody<DiffResponse>(res);
}
