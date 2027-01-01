import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ConfigDefaults, ModelAssignmentStatus } from "~/client/types";
import { ModelRoutingControl, ModelsPage } from "./ModelRouting";

const mockSetModelAssignment = vi.fn();
const mockSetMaxConcurrency = vi.fn();
let mockConfig: ConfigDefaults;
let mockMaxConcurrency = 4;

function assignment(
  role: ModelAssignmentStatus["role"],
  label: string,
  options: {
    model?: string;
    fallbacks?: string[];
  } = {},
): ModelAssignmentStatus {
  return {
    role,
    label,
    model: options.model ?? "swe-2-1-medium",
    fallbacks: options.fallbacks ?? ["swe-2-medium", "gpt-6-luna-medium"],
    paused: false,
    primary_cooling_down: false,
  };
}

function buildConfig(): ConfigDefaults {
  return {
    provider: "devin",
    model: "swe-2-1-medium",
    fallbacks: ["swe-2-medium", "gpt-6-luna-medium"],
    model_options: [
      { model: "swe-2-1-medium", label: "SWE-2.1 Medium (medium thinking)" },
      { model: "swe-2-medium", label: "SWE-2 Medium" },
      { model: "gpt-6-luna-medium", label: "GPT-6 Luna Medium Thinking" },
    ],
    model_pools: [
      {
        key: "swe",
        label: "SWE",
        models: ["swe-2-1-medium", "swe-2-medium"],
        max_concurrent: 2,
        active: 0,
        cooling_down: false,
        cooldown_estimated: false,
      },
      {
        key: "gpt",
        label: "GPT-6 Luna",
        models: ["gpt-6-luna-medium"],
        max_concurrent: 2,
        active: 0,
        cooling_down: false,
        cooldown_estimated: false,
      },
    ],
    model_assignments: [
      assignment("scheduler", "Scheduler"),
      assignment("ai-1", "AI 1"),
      assignment("ai-2", "AI 2", {
        model: "gpt-6-luna-medium",
        fallbacks: ["swe-2-1-medium", "swe-2-medium"],
      }),
      assignment("ai-3", "AI 3"),
      assignment("ai-4", "AI 4"),
    ],
    mode: "supervised",
    task_types: [],
  };
}

vi.mock("~/client/config", () => ({
  useConfig: () => ({ data: mockConfig, error: null, isLoading: false }),
  useSetModelAssignment: () => ({
    mutate: mockSetModelAssignment,
    error: null,
    isPending: false,
  }),
}));

vi.mock("~/client/hooks", () => ({
  useSnapshot: () => ({
    data: { max_concurrency: mockMaxConcurrency },
    error: null,
    isLoading: false,
  }),
  useSendControl: () => ({
    mutate: mockSetMaxConcurrency,
    error: null,
    isPending: false,
  }),
}));

beforeEach(() => {
  mockConfig = buildConfig();
  mockSetModelAssignment.mockClear();
  mockSetMaxConcurrency.mockClear();
  mockMaxConcurrency = 4;
});

function roleCard(role: string): HTMLElement {
  const card = screen.getByRole("combobox", { name: `${role} model` }).closest("article");
  if (!(card instanceof HTMLElement)) {
    throw new Error(`${role} model card was not rendered`);
  }
  return card;
}

describe("ModelRouting", () => {
  it("renders independent selectors for Scheduler and AI 1-4", () => {
    render(<ModelsPage />);
    expect(screen.getByRole("heading", { name: "Assign a model to every seat." })).toBeVisible();

    for (const role of ["Scheduler", "AI 1", "AI 2", "AI 3", "AI 4"]) {
      expect(screen.getByRole("combobox", { name: `${role} model` })).toBeVisible();
    }
    expect(screen.getByRole("combobox", { name: "AI 2 model" })).toHaveValue("gpt-6-luna-medium");
  });

  it("shows a full fallback chain for each independently selected primary", () => {
    render(<ModelRoutingControl />);
    const ai2 = within(screen.getByRole("group", { name: "AI 2 fallback order" }));
    expect(ai2.getByText("SWE-2.1 Medium (medium thinking)")).toBeInTheDocument();
    expect(ai2.getByText("SWE-2 Medium")).toBeInTheDocument();
  });

  it("shows pool capacity and provider-reported rate-limit details", () => {
    mockConfig.model_pools[0].active = 2;
    mockConfig.model_pools[1].cooling_down = true;
    mockConfig.model_pools[1].cooldown_until = "2026-01-02T15:07:05Z";
    mockConfig.model_pools[1].last_rate_limit_at = "2026-01-02T15:00:00Z";
    mockConfig.model_pools[1].last_error =
      "Reached free model rate limit. Your limit will reset in 7 minutes.";
    render(<ModelRoutingControl />);

    expect(screen.getByText("2/2")).toBeInTheDocument();
    expect(screen.getByText(/Rate-limited until/)).toBeInTheDocument();
    expect(screen.getByText(/Rate limit ·/)).toBeInTheDocument();
  });

  it("labels a role paused when every model pool is cooling down", () => {
    for (const pool of mockConfig.model_pools) {
      pool.cooling_down = true;
      pool.cooldown_until = "2026-01-02T15:07:05Z";
    }
    mockConfig.model_assignments[2].paused = true;
    mockConfig.model_assignments[2].retry_at = "2026-01-02T15:07:05Z";
    render(<ModelRoutingControl />);

    expect(within(roleCard("AI 2")).getByText(/Paused until/)).toBeInTheDocument();
  });

  it("saves a model choice for only the selected role", async () => {
    const user = userEvent.setup();
    render(<ModelRoutingControl />);

    await user.selectOptions(
      screen.getByRole("combobox", { name: "AI 3 model" }),
      "gpt-6-luna-medium",
    );

    expect(mockSetModelAssignment).toHaveBeenCalledWith(
      { role: "ai-3", model: "gpt-6-luna-medium" },
      expect.objectContaining({ onSuccess: expect.any(Function) }),
    );
  });

  it("sets the live concurrent-agent ceiling through Noodle's control path", async () => {
    const user = userEvent.setup();
    render(<ModelsPage />);

    await user.selectOptions(
      screen.getByRole("combobox", { name: "Maximum concurrent agents" }),
      "1",
    );

    expect(mockSetMaxConcurrency).toHaveBeenCalledWith({
      action: "set-max-concurrency",
      value: "1",
    });
  });
});
