import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Sidebar } from "./Sidebar";
import { buildSnapshot, buildOrder, buildStage, buildSession } from "../test-utils";
import type { Snapshot, ChannelId, ConfigDefaults } from "~/client";

const mockSetActiveChannel = vi.fn();
const mockSetDefaultModel = vi.fn();
const mockNavigate = vi.fn();
let mockActiveChannel: ChannelId = { type: "scheduler" };
let mockSnapshot: Snapshot = buildSnapshot();
let mockPathname = "/";
let mockConfig: ConfigDefaults = {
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

vi.mock("~/client", async () => {
  const actual = await vi.importActual("~/client");
  return {
    ...(actual as object),
    useSuspenseSnapshot: () => ({ data: mockSnapshot }),
    useWSStatus: () => "connected" as const,
    useConfig: () => ({ data: mockConfig, error: null, isLoading: false }),
    useSetDefaultModel: () => ({
      mutate: mockSetDefaultModel,
      error: null,
      isPending: false,
    }),
    useActiveChannel: () => ({
      activeChannel: mockActiveChannel,
      setActiveChannel: mockSetActiveChannel,
    }),
  };
});

vi.mock("@tanstack/react-router", () => ({
  useLocation: () => ({ pathname: mockPathname }),
  useNavigate: () => mockNavigate,
  Link: ({
    to,
    children,
    className,
  }: {
    to: string;
    children: React.ReactNode;
    className?: string;
  }) => (
    <a href={to} className={className}>
      {children}
    </a>
  ),
}));

beforeEach(() => {
  mockActiveChannel = { type: "scheduler" };
  mockSnapshot = buildSnapshot();
  mockPathname = "/";
  mockConfig = {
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
  mockSetActiveChannel.mockClear();
  mockSetDefaultModel.mockClear();
  mockNavigate.mockClear();
});

describe("Sidebar", () => {
  it("renders nav links", () => {
    render(<Sidebar />);
    expect(screen.getByText("Dashboard")).toBeInTheDocument();
    expect(screen.getByText("Live Feed")).toBeInTheDocument();
    expect(screen.getByText("Topology")).toBeInTheDocument();
    expect(screen.getByText("Repositories")).toBeInTheDocument();
  });

  it("shows primary and fallback models in priority order", () => {
    render(<Sidebar />);

    expect(screen.getByRole("combobox", { name: "Default model for new work" })).toHaveValue(
      "swe-2-1-medium",
    );
    const priority = within(screen.getByRole("list", { name: "Model priority" }));
    expect(priority.getAllByRole("listitem")).toHaveLength(3);
    expect(priority.getByText("Primary · SWE pool")).toBeInTheDocument();
    expect(priority.getByText("Fallback · GPT-6 Luna pool")).toBeInTheDocument();
  });

  it("shows pool capacity and a provider-reported rate-limit cooldown", () => {
    mockConfig.model_pools[0].active = 2;
    mockConfig.model_pools[1].cooling_down = true;
    mockConfig.model_pools[1].cooldown_until = "2026-01-02T15:07:05Z";
    mockConfig.model_pools[1].last_rate_limit_at = "2026-01-02T15:00:00Z";
    mockConfig.model_pools[1].last_error =
      "Reached free model rate limit. Your limit will reset in 7 minutes.";
    render(<Sidebar />);

    expect(screen.getByText("2/2")).toBeInTheDocument();
    expect(screen.getByText(/Rate-limited until/)).toBeInTheDocument();
    expect(screen.getByText(/Rate limit ·/)).toBeInTheDocument();
  });

  it("labels a fallback cooldown as an estimate when reset time is unavailable", () => {
    mockConfig.model_pools[1].cooling_down = true;
    mockConfig.model_pools[1].cooldown_estimated = true;
    render(<Sidebar />);

    expect(screen.getByText("Estimated cooldown until time unavailable")).toBeInTheDocument();
  });

  it("queues a selected model for future scheduling", async () => {
    const user = userEvent.setup();
    render(<Sidebar />);

    await user.selectOptions(
      screen.getByRole("combobox", { name: "Default model for new work" }),
      "swe-2-medium",
    );

    expect(mockSetDefaultModel).toHaveBeenCalledWith(
      "swe-2-medium",
      expect.objectContaining({ onSuccess: expect.any(Function) }),
    );
  });

  it("renders scheduler channel item", () => {
    render(<Sidebar />);
    expect(screen.getByText("Scheduler")).toBeInTheDocument();
  });

  it("renders orders from snapshot", () => {
    mockSnapshot = buildSnapshot({
      orders: [
        buildOrder({
          id: "order-1",
          title: "Fix auth bug",
          status: "active",
          stages: [
            buildStage({ status: "completed", task_key: "test", session_id: "s1" }),
            buildStage({ status: "active", task_key: "execute", session_id: "s2" }),
          ],
        }),
      ],
    });
    render(<Sidebar />);
    expect(screen.getByText("Fix auth bug")).toBeInTheDocument();
  });

  it("renders repeated stage signatures as distinct indexed labels", async () => {
    mockSnapshot = buildSnapshot({
      orders: [
        buildOrder({
          id: "order-dup",
          title: "Duplicate signature order",
          status: "active",
          stages: [
            buildStage({ status: "completed", task_key: "execute" }),
            buildStage({ status: "completed", task_key: "execute" }),
            buildStage({ status: "pending", task_key: "execute" }),
            buildStage({ status: "pending", task_key: "execute" }),
          ],
        }),
      ],
    });
    render(<Sidebar />);
    const user = userEvent.setup();
    await user.click(screen.getByText("Duplicate signature order"));
    expect(screen.getByText("execute 1")).toBeInTheDocument();
    expect(screen.getByText("execute 2")).toBeInTheDocument();
    expect(screen.getByText("execute 3")).toBeInTheDocument();
    expect(screen.getByText("execute 4")).toBeInTheDocument();
  });

  it("shows schedule bootstrap order in sidebar during bootstrap session", () => {
    mockSnapshot = buildSnapshot({
      sessions: [
        buildSession({
          id: "bootstrap-schedule-123",
          task_key: "schedule",
          status: "running",
        }),
      ],
      orders: [
        buildOrder({
          id: "schedule",
          title: "scheduling tasks based on your backlog",
          status: "active",
          stages: [buildStage({ status: "pending", task_key: "schedule" })],
        }),
      ],
    });

    render(<Sidebar />);
    expect(screen.getByText("Bootstrapping schedule skill")).toBeInTheDocument();
  });

  it("shows schedule bootstrap order in sidebar while bootstrap is pending", () => {
    mockSnapshot = buildSnapshot({
      loop_state: "running",
      sessions: [],
      orders: [
        buildOrder({
          id: "schedule",
          title: "scheduling tasks based on your backlog",
          status: "active",
          stages: [buildStage({ status: "pending", task_key: "schedule" })],
        }),
      ],
    });

    render(<Sidebar />);
    expect(screen.getByText("Bootstrapping schedule skill")).toBeInTheDocument();
  });

  it("navigates to / when Scheduler clicked", async () => {
    mockActiveChannel = { type: "agent", sessionId: "s1" };
    render(<Sidebar />);
    const user = userEvent.setup();
    await user.click(screen.getByText("Scheduler"));
    expect(mockNavigate).toHaveBeenCalledWith({ to: "/" });
  });

  it("navigates to actor route when stage with session_id clicked", async () => {
    mockSnapshot = buildSnapshot({
      orders: [
        buildOrder({
          id: "order-1",
          title: "Test order",
          status: "active",
          stages: [buildStage({ status: "active", task_key: "execute", session_id: "s1" })],
        }),
      ],
    });
    render(<Sidebar />);
    const user = userEvent.setup();
    // Click to expand the order first
    await user.click(screen.getByText("Test order"));
    await user.click(screen.getByText("execute 1"));
    expect(mockNavigate).toHaveBeenCalledWith({ to: "/actor/$id", params: { id: "s1" } });
  });

  it("navigates to bootstrap actor when clicking schedule stage during bootstrap", async () => {
    mockSnapshot = buildSnapshot({
      sessions: [
        buildSession({
          id: "bootstrap-schedule-123",
          task_key: "schedule",
          status: "running",
        }),
      ],
      orders: [
        buildOrder({
          id: "schedule",
          title: "scheduling tasks based on your backlog",
          status: "active",
          stages: [buildStage({ status: "pending", task_key: "schedule" })],
        }),
      ],
    });

    render(<Sidebar />);
    const user = userEvent.setup();
    await user.click(screen.getByText("Bootstrapping schedule skill"));
    await user.click(screen.getByText("schedule 1"));
    expect(mockNavigate).toHaveBeenCalledWith({
      to: "/actor/$id",
      params: { id: "bootstrap-schedule-123" },
    });
  });

  it("displays total cost in footer", () => {
    mockSnapshot = buildSnapshot({ total_cost_usd: 3.45 });
    render(<Sidebar />);
    expect(screen.getByText("$3.45")).toBeInTheDocument();
  });

  it("highlights active nav link", () => {
    render(<Sidebar />);
    const liveFeed = screen.getByText("Live Feed");
    const link = liveFeed.closest("a");
    expect(link?.className).toContain("active");
  });

  it("navigates to actor route from non-feed page", async () => {
    mockPathname = "/dashboard";
    mockSnapshot = buildSnapshot({
      orders: [
        buildOrder({
          id: "order-1",
          title: "Test order",
          status: "active",
          stages: [buildStage({ status: "active", task_key: "execute", session_id: "s1" })],
        }),
      ],
    });
    render(<Sidebar />);
    const user = userEvent.setup();
    // Click to expand the order first
    await user.click(screen.getByText("Test order"));
    await user.click(screen.getByText("execute 1"));
    expect(mockNavigate).toHaveBeenCalledWith({ to: "/actor/$id", params: { id: "s1" } });
  });

  it("navigates to / when Scheduler clicked from feed page", async () => {
    mockPathname = "/";
    render(<Sidebar />);
    const user = userEvent.setup();
    await user.click(screen.getByText("Scheduler"));
    expect(mockNavigate).toHaveBeenCalledWith({ to: "/" });
  });

  it("renders logo mark", () => {
    const { container } = render(<Sidebar />);
    expect(container.querySelector(".logo-mark")).toBeTruthy();
  });

  it("renders agent avatar for scheduler", () => {
    const { container } = render(<Sidebar />);
    const avatar = container.querySelector(".agent-avatar");
    expect(avatar).toBeTruthy();
    expect(avatar?.textContent).toBe("S");
  });
});
