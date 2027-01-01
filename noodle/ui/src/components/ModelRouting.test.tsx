import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ConfigDefaults, ModelAssignmentStatus } from "~/client/types";
import { ModelRoutingControl, ModelsPage } from "./ModelRouting";

const mockUpdateAssignment = vi.fn();
const mockAddAgent = vi.fn();
const mockRemoveAgent = vi.fn();
const mockSetMaxConcurrency = vi.fn();
let mockConfig: ConfigDefaults;
let mockMaxConcurrency = 4;

function assignment(
  role: ModelAssignmentStatus["role"],
  label: string,
  options: {
    model?: string;
    fallbacks?: string[];
    disabled?: boolean;
    use_defaults?: boolean;
    max_subagents?: number;
  } = {},
): ModelAssignmentStatus {
  return {
    role,
    label,
    model: options.model ?? "swe-2-1-medium",
    fallbacks: options.fallbacks ?? ["swe-2-medium", "gpt-6-luna-medium"],
    disabled: options.disabled ?? false,
    use_defaults: options.use_defaults ?? false,
    max_subagents: options.max_subagents ?? 0,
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
        max_concurrent: 10,
        active: 0,
        cooling_down: false,
        cooldown_estimated: false,
      },
      {
        key: "gpt",
        label: "GPT-6 Luna",
        models: ["gpt-6-luna-medium"],
        max_concurrent: 10,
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
  useUpdateModelAssignment: () => ({
    mutate: mockUpdateAssignment,
    error: null,
    isPending: false,
  }),
  useAddModelAgent: () => ({
    mutate: mockAddAgent,
    error: null,
    isPending: false,
  }),
  useRemoveModelAgent: () => ({
    mutate: mockRemoveAgent,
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
  mockUpdateAssignment.mockClear();
  mockAddAgent.mockClear();
  mockRemoveAgent.mockClear();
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
  it("renders independent selectors for Scheduler and the configured agents", () => {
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

  it("adds a chosen fallback model to the ordered chain", async () => {
    const user = userEvent.setup();
    mockConfig.model_assignments[1].fallbacks = [];
    render(<ModelRoutingControl />);

    await user.selectOptions(
      screen.getByRole("combobox", { name: "AI 1 add fallback" }),
      "swe-2-medium",
    );

    expect(mockUpdateAssignment).toHaveBeenCalledWith(
      {
        role: "ai-1",
        update: {
          disabled: false,
          use_defaults: false,
          max_subagents: 0,
          model: "swe-2-1-medium",
          fallbacks: ["swe-2-medium"],
        },
      },
      expect.anything(),
    );
  });

  it("never offers the selected primary as its own fallback", () => {
    mockConfig.model_assignments[1].fallbacks = [];
    render(<ModelRoutingControl />);

    const select = screen.getByRole("combobox", { name: "AI 1 add fallback" });
    const values = within(select)
      .getAllByRole("option")
      .map((option) => option.getAttribute("value"));
    expect(values).not.toContain("swe-2-1-medium");
    expect(values).toContain("swe-2-medium");
  });

  it("clears the fallback chain when the last fallback is removed", async () => {
    const user = userEvent.setup();
    mockConfig.model_assignments[1].fallbacks = ["swe-2-medium"];
    render(<ModelRoutingControl />);

    await user.click(
      screen.getByRole("button", { name: "Remove SWE-2 Medium from AI 1 fallbacks" }),
    );

    expect(mockUpdateAssignment).toHaveBeenCalledWith(
      {
        role: "ai-1",
        update: {
          disabled: false,
          use_defaults: false,
          max_subagents: 0,
          model: "swe-2-1-medium",
          fallbacks: [],
        },
      },
      expect.anything(),
    );
  });

  it("shows the inherited primary and fallback chain for use_defaults profiles", () => {
    mockConfig.model_assignments[1].use_defaults = true;
    render(<ModelRoutingControl />);

    const card = roleCard("AI 1");
    expect(within(card).getByRole("combobox", { name: "AI 1 model" })).toBeDisabled();
    expect(within(card).getByRole("combobox", { name: "AI 1 add fallback" })).toBeDisabled();
    const fallbacks = within(card).getByRole("group", { name: "AI 1 fallback order" });
    expect(within(fallbacks).getByText("SWE-2 Medium")).toBeInTheDocument();
    expect(within(fallbacks).getByText("GPT-6 Luna Medium Thinking")).toBeInTheDocument();
    expect(
      within(card).getByText("Inheriting the configured routing defaults."),
    ).toBeInTheDocument();
  });

  it("labels a zero subagent cap as None", () => {
    mockConfig.model_assignments[1].max_subagents = 0;
    render(<ModelRoutingControl />);
    const select = screen.getByRole("combobox", { name: "AI 1 max subagents" });
    const labels = within(select)
      .getAllByRole("option")
      .map((o) => o.textContent);
    expect(labels[0]).toBe("None");
    expect(labels).not.toContain("Unlimited");
  });

  it("shows pool capacity and provider-reported rate-limit details", () => {
    mockConfig.model_pools[0].active = 2;
    mockConfig.model_pools[1].cooling_down = true;
    mockConfig.model_pools[1].cooldown_until = "2026-01-02T15:07:05Z";
    mockConfig.model_pools[1].last_rate_limit_at = "2026-01-02T15:00:00Z";
    mockConfig.model_pools[1].last_error =
      "Reached free model rate limit. Your limit will reset in 7 minutes.";
    render(<ModelRoutingControl />);

    expect(screen.getByText("2/10")).toBeInTheDocument();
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

    expect(mockUpdateAssignment).toHaveBeenCalledWith(
      {
        role: "ai-3",
        update: {
          model: "gpt-6-luna-medium",
          disabled: false,
          use_defaults: false,
          max_subagents: 0,
        },
      },
      expect.objectContaining({ onSuccess: expect.any(Function) }),
    );
  });

  it("adds an agent profile through the add control", async () => {
    const user = userEvent.setup();
    render(<ModelRoutingControl />);

    await user.click(screen.getByRole("button", { name: /Add agent profile \(4\/10\)/ }));

    expect(mockAddAgent).toHaveBeenCalled();
  });

  it("hides the add control once ten agents are configured", () => {
    for (let i = 5; i <= 10; i++) {
      mockConfig.model_assignments.push(
        assignment(`ai-${i}` as ModelAssignmentStatus["role"], `AI ${i}`),
      );
    }
    render(<ModelRoutingControl />);
    expect(screen.queryByRole("button", { name: /Add agent profile/ })).toBeNull();
  });

  it("disables an agent profile without removing it", async () => {
    const user = userEvent.setup();
    render(<ModelRoutingControl />);

    await user.click(screen.getByRole("checkbox", { name: "AI 2 enabled" }));

    expect(mockUpdateAssignment).toHaveBeenCalledWith(
      {
        role: "ai-2",
        update: {
          disabled: true,
          use_defaults: false,
          max_subagents: 0,
          model: "gpt-6-luna-medium",
          fallbacks: ["swe-2-1-medium", "swe-2-medium"],
        },
      },
      expect.anything(),
    );
  });

  it("removes an agent profile", async () => {
    const user = userEvent.setup();
    render(<ModelRoutingControl />);

    await user.click(screen.getByRole("button", { name: "Remove AI 4" }));

    expect(mockRemoveAgent).toHaveBeenCalledWith({ role: "ai-4" });
  });

  it("switches a profile to inherited routing defaults", async () => {
    const user = userEvent.setup();
    render(<ModelRoutingControl />);

    await user.click(screen.getByRole("checkbox", { name: "AI 2 inherit defaults" }));

    expect(mockUpdateAssignment).toHaveBeenCalledWith(
      {
        role: "ai-2",
        update: { disabled: false, use_defaults: true, max_subagents: 0 },
      },
      expect.anything(),
    );
  });

  it("sets a per-session subagent cap on a profile", async () => {
    const user = userEvent.setup();
    render(<ModelRoutingControl />);

    await user.selectOptions(screen.getByRole("combobox", { name: "AI 1 max subagents" }), "3");

    expect(mockUpdateAssignment).toHaveBeenCalledWith(
      {
        role: "ai-1",
        update: {
          disabled: false,
          use_defaults: false,
          max_subagents: 3,
          model: "swe-2-1-medium",
          fallbacks: ["swe-2-medium", "gpt-6-luna-medium"],
        },
      },
      expect.anything(),
    );
  });

  it("offers concurrency values from one through ten", () => {
    mockMaxConcurrency = 10;
    render(<ModelsPage />);
    const select = screen.getByRole("combobox", { name: "Maximum concurrent agents" });
    const labels = within(select)
      .getAllByRole("option")
      .map((o) => o.textContent);
    expect(labels).toContain("10 agents");
    expect(labels).toContain("1 agent");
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
