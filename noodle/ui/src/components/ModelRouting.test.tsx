import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ConfigDefaults } from "~/client";
import { ModelRoutingControl, ModelsPage } from "./ModelRouting";

const mockSetDefaultModel = vi.fn();
let mockConfig: ConfigDefaults;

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
    temporary_override: false,
    mode: "supervised",
    task_types: [],
  };
}

vi.mock("~/client", () => ({
  useConfig: () => ({ data: mockConfig, error: null, isLoading: false }),
  useSetDefaultModel: () => ({
    mutate: mockSetDefaultModel,
    error: null,
    isPending: false,
  }),
}));

beforeEach(() => {
  mockConfig = buildConfig();
  mockSetDefaultModel.mockClear();
});

describe("ModelRouting", () => {
  it("renders the model controls on the Models page", () => {
    render(<ModelsPage />);
    expect(screen.getByRole("heading", { name: "Choose what Noodle tries first." })).toBeVisible();
    expect(screen.getByRole("combobox", { name: "Default model for new work" })).toHaveValue(
      "swe-2-1-medium",
    );
  });

  it("shows primary and fallback models in priority order", () => {
    render(<ModelRoutingControl />);

    const priority = within(screen.getByRole("list", { name: "Model priority" }));
    expect(priority.getAllByRole("listitem")).toHaveLength(3);
    expect(priority.getByText("Primary · SWE pool")).toBeInTheDocument();
    expect(priority.getByText("Fallback · GPT-6 Luna pool")).toBeInTheDocument();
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

  it("labels a fallback cooldown as an estimate when reset time is unavailable", () => {
    mockConfig.model_pools[1].cooling_down = true;
    mockConfig.model_pools[1].cooldown_estimated = true;
    render(<ModelRoutingControl />);

    expect(screen.getByText("Estimated cooldown until time unavailable")).toBeInTheDocument();
  });

  it("queues a selected model for future scheduling", async () => {
    const user = userEvent.setup();
    render(<ModelRoutingControl />);

    await user.selectOptions(
      screen.getByRole("combobox", { name: "Default model for new work" }),
      "swe-2-medium",
    );

    expect(mockSetDefaultModel).toHaveBeenCalledWith(
      "swe-2-medium",
      expect.objectContaining({ onSuccess: expect.any(Function) }),
    );
  });
});
