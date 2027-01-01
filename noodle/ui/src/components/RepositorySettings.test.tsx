import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { RepositorySettings } from "~/client";
import { RepositorySettingsPage } from "./RepositorySettings";

const mockFetch = vi.fn();
let currentSettings: RepositorySettings;
let updatedSettings: RepositorySettings;

vi.stubGlobal("fetch", mockFetch);

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <RepositorySettingsPage />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  currentSettings = {
    issue_sources: [{ name: "collaborator/service", permission: "WRITE" }],
    excluded_project_repositories: ["skip/repo", "collaborator/service"],
    project_repositories: ["board/repo", "skip/repo", "collaborator/service"],
  };
  updatedSettings = {
    issue_sources: [],
    excluded_project_repositories: ["skip/repo", "board/repo"],
    project_repositories: ["board/repo", "skip/repo"],
  };
  mockFetch.mockReset();
  mockFetch.mockImplementation((input: RequestInfo | URL, init?: RequestInit) => {
    if (String(input) === "/api/repositories" && init?.method === "PUT") {
      return Promise.resolve(Response.json(updatedSettings));
    }
    if (String(input) === "/api/repositories/rescan" && init?.method === "POST") {
      return Promise.resolve(
        Response.json({
          repository: "collaborator/service",
          completed_markers_cleared: 2,
        }),
      );
    }
    return Promise.resolve(Response.json(currentSettings));
  });
});

describe("RepositorySettingsPage", () => {
  it("shows project-board exclusions and linked write access", async () => {
    renderPage();

    expect(await screen.findByText("board/repo")).toBeInTheDocument();
    expect(screen.getByText("skip/repo")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "collaborator/service" })).toBeInTheDocument();
    expect(
      screen.queryByRole("checkbox", {
        name: "Include collaborator/service from the project board",
      }),
    ).not.toBeInTheDocument();
    expect(screen.getByText("WRITE at link time")).toBeInTheDocument();
    expect(screen.getByText("Uses your signed-in GitHub CLI account")).toBeInTheDocument();
  });

  it("lists Kyron and project-dashboard as independent Project exclusions", async () => {
    currentSettings = {
      ...currentSettings,
      excluded_project_repositories: [],
      project_repositories: ["markbentzjr/kyron", "markbentzjr/project-dashboard"],
    };
    renderPage();

    expect(
      await screen.findByRole("checkbox", {
        name: "Include markbentzjr/kyron from the project board",
      }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("checkbox", {
        name: "Include markbentzjr/project-dashboard from the project board",
      }),
    ).toBeInTheDocument();
  });

  it("updates project-board inclusion from its checkbox", async () => {
    const user = userEvent.setup();
    renderPage();
    const checkbox = await screen.findByRole("checkbox", {
      name: "Include board/repo from the project board",
    });

    await user.click(checkbox);

    await waitFor(() => {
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
  });

  it("links a repository issue source through the access-checked API", async () => {
    const user = userEvent.setup();
    renderPage();

    await user.type(
      await screen.findByLabelText("Link a repository you can write to"),
      "new-owner/tool",
    );
    await user.click(screen.getByRole("button", { name: "Link issues" }));

    await waitFor(() => {
      expect(mockFetch).toHaveBeenCalledWith("/api/repositories", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          repository: "new-owner/tool",
          source: "issues",
          enabled: true,
        }),
      });
    });
    expect(await screen.findByRole("status")).toHaveTextContent("Repository scope saved.");
  });

  it("clears local completion markers to rescan a linked feed", async () => {
    const user = userEvent.setup();
    renderPage();

    await user.click(
      await screen.findByRole("button", {
        name: "Re-scan collaborator/service open issues",
      }),
    );

    await waitFor(() => {
      expect(mockFetch).toHaveBeenCalledWith("/api/repositories/rescan", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ repository: "collaborator/service" }),
      });
    });
    expect(await screen.findByRole("status")).toHaveTextContent(
      "2 local completion markers cleared. Open issues are eligible on the next sync.",
    );
  });

  it("unlinks a direct source and clears its local completion markers", async () => {
    const user = userEvent.setup();
    renderPage();

    await user.click(
      await screen.findByRole("button", {
        name: "Unlink collaborator/service",
      }),
    );

    await waitFor(() => {
      expect(mockFetch).toHaveBeenCalledWith("/api/repositories", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          repository: "collaborator/service",
          source: "issues",
          enabled: false,
        }),
      });
    });
    expect(await screen.findByRole("status")).toHaveTextContent(
      "Issue source unlinked. Local completion markers cleared.",
    );
  });

  it("shows write-access failures without adding the repository", async () => {
    mockFetch.mockImplementation((input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input) === "/api/repositories" && init?.method === "PUT") {
        return Promise.resolve(
          new Response("new-owner/tool requires write access", { status: 422 }),
        );
      }
      return Promise.resolve(Response.json(currentSettings));
    });
    const user = userEvent.setup();
    renderPage();

    await user.type(
      await screen.findByLabelText("Link a repository you can write to"),
      "new-owner/tool",
    );
    await user.click(screen.getByRole("button", { name: "Link issues" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "new-owner/tool requires write access",
    );
  });
});
