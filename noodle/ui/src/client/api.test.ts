import { describe, expect, it, vi, beforeEach } from "vitest";
import {
  fetchSnapshot,
  fetchConfig,
  fetchRepositories,
  fetchReviewDiff,
  rescanRepositoryIssues,
  sendControl,
  updateModelAssignment,
  addModelAgent,
  removeModelAgent,
  setRepositorySelection,
} from "./api";

const mockFetch = vi.fn();
vi.stubGlobal("fetch", mockFetch);

beforeEach(() => {
  mockFetch.mockReset();
});

function jsonResponse(data: unknown, status = 200) {
  return Response.json(data, {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("fetchSnapshot", () => {
  it("fetches and returns snapshot data", async () => {
    const data = { loop_state: "running", sessions: [] };
    mockFetch.mockResolvedValue(jsonResponse(data));

    const result = await fetchSnapshot();
    // normalizeSnapshot fills in missing array fields with defaults.
    expect(result).toMatchObject(data);
    expect(mockFetch).toHaveBeenCalledWith("/api/snapshot", { signal: undefined });
  });

  it("throws on non-OK response", async () => {
    mockFetch.mockResolvedValue(jsonResponse({}, 500));
    await expect(fetchSnapshot()).rejects.toThrow("fetchSnapshot: 500");
  });
});

describe("fetchConfig", () => {
  it("fetches and returns config", async () => {
    const data = {
      provider: "claude",
      model: "opus",
      fallbacks: [],
      model_options: [],
      model_pools: [],
      model_assignments: [],
      mode: "supervised",
      task_types: [],
    };
    mockFetch.mockResolvedValue(jsonResponse(data));

    const result = await fetchConfig();
    expect(result).toEqual(data);
    expect(mockFetch).toHaveBeenCalledWith("/api/config");
  });

  it("throws on non-OK response", async () => {
    mockFetch.mockResolvedValue(jsonResponse({}, 403));
    await expect(fetchConfig()).rejects.toThrow("fetchConfig: 403");
  });
});

describe("updateModelAssignment", () => {
  it("persists a model choice for one role", async () => {
    const data = [
      {
        role: "ai-2",
        label: "AI 2",
        model: "gpt-6-luna-medium",
        fallbacks: ["swe-2-1-medium", "swe-2-medium"],
        paused: false,
        primary_cooling_down: false,
      },
    ];
    mockFetch.mockResolvedValue(jsonResponse(data));

    const result = await updateModelAssignment("ai-2", { model: "gpt-6-luna-medium" });
    expect(result).toEqual(data);
    expect(mockFetch).toHaveBeenCalledWith("/api/config/models/ai-2", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ model: "gpt-6-luna-medium" }),
    });
  });

  it("surfaces model selection errors", async () => {
    mockFetch.mockResolvedValue(jsonResponse({}, 400));
    await expect(updateModelAssignment("ai-1", { model: "unknown-model" })).rejects.toThrow(
      "updateModelAssignment: 400",
    );
  });
});

describe("model agent add/remove", () => {
  it("adds an agent profile", async () => {
    mockFetch.mockResolvedValue(jsonResponse([]));
    await addModelAgent();
    expect(mockFetch).toHaveBeenCalledWith("/api/config/models", { method: "POST" });
  });

  it("removes an agent profile", async () => {
    mockFetch.mockResolvedValue(jsonResponse([]));
    await removeModelAgent("ai-5");
    expect(mockFetch).toHaveBeenCalledWith("/api/config/models/ai-5", { method: "DELETE" });
  });
});

describe("repository settings API", () => {
  it("fetches the linked repository scope", async () => {
    const data = {
      issue_sources: [{ name: "collaborator/repo", permission: "WRITE" }],
      excluded_project_repositories: ["skip/repo"],
      project_repositories: ["board/repo"],
    };
    mockFetch.mockResolvedValue(jsonResponse(data));

    await expect(fetchRepositories()).resolves.toEqual(data);
    expect(mockFetch).toHaveBeenCalledWith("/api/repositories");
  });

  it("rejects malformed repository data from the API boundary", async () => {
    mockFetch.mockResolvedValue(
      jsonResponse({
        issue_sources: [{ name: "owner/repo", permission: "READ" }],
        excluded_project_repositories: [],
        project_repositories: [],
      }),
    );

    await expect(fetchRepositories()).rejects.toThrow("repository settings response is invalid");
  });

  it("updates repository inclusion through the settings API", async () => {
    const data = {
      issue_sources: [],
      excluded_project_repositories: ["skip/repo"],
      project_repositories: ["board/repo"],
    };
    mockFetch.mockResolvedValue(jsonResponse(data));

    const result = await setRepositorySelection({
      repository: "board/repo",
      source: "project",
      enabled: false,
    });

    expect(result).toEqual(data);
    expect(mockFetch).toHaveBeenCalledWith("/api/repositories", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        repository: "board/repo",
        source: "project",
        enabled: false,
      }),
    });
  });

  it("shows access-check errors when linking a repository", async () => {
    mockFetch.mockResolvedValue(new Response("owner/repo requires write access", { status: 422 }));
    await expect(
      setRepositorySelection({
        repository: "owner/repo",
        source: "issues",
        enabled: true,
      }),
    ).rejects.toThrow("owner/repo requires write access");
  });

  it("clears local completion markers to rescan linked issues", async () => {
    const data = { repository: "collaborator/service", completed_markers_cleared: 2 };
    mockFetch.mockResolvedValue(jsonResponse(data));

    const result = await rescanRepositoryIssues("collaborator/service");

    expect(result).toEqual(data);
    expect(mockFetch).toHaveBeenCalledWith("/api/repositories/rescan", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ repository: "collaborator/service" }),
    });
  });
});

describe("fetchReviewDiff", () => {
  it("fetches diff for a review", async () => {
    const data = { diff: "--- a/file\n+++ b/file", stat: "1 file changed" };
    mockFetch.mockResolvedValue(jsonResponse(data));

    const result = await fetchReviewDiff("order-1");
    expect(result).toEqual(data);
    expect(mockFetch).toHaveBeenCalledWith("/api/reviews/order-1/diff");
  });

  it("encodes the review id", async () => {
    mockFetch.mockResolvedValue(jsonResponse({ diff: "", stat: "" }));
    await fetchReviewDiff("order/1");
    expect(mockFetch).toHaveBeenCalledWith("/api/reviews/order%2F1/diff");
  });
});

describe("sendControl", () => {
  it("sends a control command via POST", async () => {
    const ack = { id: "1", action: "pause", status: "ok", at: "2025-01-01T00:00:00Z" };
    mockFetch.mockResolvedValue(jsonResponse(ack));

    const result = await sendControl({ action: "pause" });
    expect(result).toEqual(ack);
    expect(mockFetch).toHaveBeenCalledWith("/api/control", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ action: "pause" }),
    });
  });

  it("throws on non-OK response", async () => {
    mockFetch.mockResolvedValue(jsonResponse({}, 400));
    await expect(sendControl({ action: "pause" })).rejects.toThrow("sendControl: 400");
  });
});
