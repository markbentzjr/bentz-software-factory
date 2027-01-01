import { useState } from "react";
import type { FormEvent } from "react";
import { ExternalLink, GitBranch, Link2, RefreshCw, ShieldCheck, Unlink } from "lucide-react";
import { useRepositories, useRescanRepositoryIssues, useSetRepositorySelection } from "~/client";
import type { RepositorySelectionChange } from "~/client";

function repositoryURL(name: string): string {
  return `https://github.com/${name}`;
}

export function RepositorySettingsPage() {
  const { data, error, isLoading } = useRepositories();
  const selection = useSetRepositorySelection();
  const rescan = useRescanRepositoryIssues();
  const [issueRepository, setIssueRepository] = useState("");
  const [excludedRepository, setExcludedRepository] = useState("");
  const [notice, setNotice] = useState("");

  function saveSelection(change: RepositorySelectionChange, onSaved?: () => void) {
    setNotice("");
    selection.mutate(change, {
      onSuccess: () => {
        setNotice("Repository scope saved.");
        onSaved?.();
      },
    });
  }

  function handleLinkIssueSource(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const repository = issueRepository.trim();
    if (!repository) {
      return;
    }
    saveSelection({ repository, source: "issues", enabled: true }, () => setIssueRepository(""));
  }

  function handleExcludeProjectRepository(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const repository = excludedRepository.trim();
    if (!repository) {
      return;
    }
    saveSelection({ repository, source: "project", enabled: false }, () =>
      setExcludedRepository(""),
    );
  }

  function handleRescan(repository: string) {
    setNotice("");
    rescan.mutate(repository, {
      onSuccess: (result) => {
        const count = result.completed_markers_cleared;
        setNotice(
          `${count} local completion marker${count === 1 ? "" : "s"} cleared. Open issues are eligible on the next sync.`,
        );
      },
    });
  }

  if (isLoading) {
    return (
      <main className="repo-settings-page" role="status">
        Loading repository scope...
      </main>
    );
  }
  if (!data) {
    return (
      <main className="repo-settings-page">
        <header className="feed-header">
          <div className="feed-title">Repository Scope</div>
        </header>
        <p className="repo-settings-error" role="alert">
          Repository settings are unavailable. {error?.message}
        </p>
      </main>
    );
  }

  const excluded = new Set(data.excluded_project_repositories);
  const busy = selection.isPending || rescan.isPending;
  const visibleProjectRepositories = data.project_repositories.filter(
    (repository) => !excluded.has(repository),
  );

  return (
    <main className="repo-settings-page">
      <header className="feed-header">
        <div className="feed-title">
          <GitBranch size={15} aria-hidden="true" />
          Repository Scope
        </div>
        <div className="repo-auth-note">
          <ShieldCheck size={13} aria-hidden="true" />
          Uses your signed-in GitHub CLI account
        </div>
      </header>

      <div className="repo-settings-scroll">
        <section className="repo-settings-intro">
          <div className="repo-settings-eyebrow">ISSUE INTAKE / SOURCE RULES</div>
          <h1>Choose where Noodle looks.</h1>
          <p>
            Project-board issues are included by default. Exclude a repository to skip its board
            items, or link a repository to scan its open issues directly. A board exclusion does not
            disable an explicitly linked issue feed.
          </p>
        </section>

        <div className="repo-settings-grid">
          <section className="repo-panel" aria-labelledby="project-repositories-title">
            <div className="repo-panel-heading">
              <span className="repo-panel-index">01</span>
              <div>
                <h2 id="project-repositories-title">Project board</h2>
                <p>Incoming targets from the latest backlog sync</p>
              </div>
            </div>

            {visibleProjectRepositories.length > 0 ? (
              <ul className="repo-scope-list" aria-label="Project board repositories">
                {visibleProjectRepositories.map((repository) => (
                  <li className="repo-scope-row" key={repository}>
                    <label className="repo-scope-check">
                      <input
                        type="checkbox"
                        checked
                        disabled={busy}
                        onChange={(event) =>
                          saveSelection({
                            repository,
                            source: "project",
                            enabled: event.currentTarget.checked,
                          })
                        }
                        aria-label={`Include ${repository} from the project board`}
                      />
                      <span className="repo-check-mark" aria-hidden="true" />
                      <span className="repo-scope-name">{repository}</span>
                    </label>
                    <a
                      className="repo-external-link"
                      href={repositoryURL(repository)}
                      target="_blank"
                      rel="noreferrer"
                      aria-label={`Open ${repository} on GitHub`}
                    >
                      <ExternalLink size={14} aria-hidden="true" />
                    </a>
                  </li>
                ))}
              </ul>
            ) : (
              <div className="repo-empty-state">
                The latest sync found no eligible project-board repositories. Enter a repository
                name below if you want to exclude it before the next sync.
              </div>
            )}

            <form className="repo-add-form" onSubmit={handleExcludeProjectRepository}>
              <label htmlFor="exclude-project-repository">
                Exclude another repository from the Project board
              </label>
              <div className="repo-form-controls">
                <input
                  id="exclude-project-repository"
                  value={excludedRepository}
                  onChange={(event) => setExcludedRepository(event.currentTarget.value)}
                  placeholder="owner/repo"
                  autoComplete="off"
                  spellCheck={false}
                  disabled={busy}
                />
                <button type="submit" disabled={busy || !excludedRepository.trim()}>
                  Exclude
                </button>
              </div>
            </form>

            {data.excluded_project_repositories.length > 0 && (
              <div className="repo-excluded-group">
                <div className="repo-subheading">Excluded from the Project board</div>
                <ul className="repo-scope-list">
                  {data.excluded_project_repositories.map((repository) => (
                    <li className="repo-scope-row repo-scope-row-excluded" key={repository}>
                      <span className="repo-scope-name">{repository}</span>
                      <button
                        type="button"
                        className="repo-text-action"
                        disabled={busy}
                        onClick={() =>
                          saveSelection({ repository, source: "project", enabled: true })
                        }
                      >
                        Re-include
                      </button>
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </section>

          <section
            className="repo-panel repo-panel-linked"
            aria-labelledby="linked-repositories-title"
          >
            <div className="repo-panel-heading">
              <span className="repo-panel-index">02</span>
              <div>
                <h2 id="linked-repositories-title">Linked issue sources</h2>
                <p>Direct open-issue feeds from any linked repository</p>
              </div>
            </div>

            <form className="repo-add-form repo-link-form" onSubmit={handleLinkIssueSource}>
              <label htmlFor="link-issue-repository">Link a repository you can write to</label>
              <div className="repo-form-controls">
                <input
                  id="link-issue-repository"
                  value={issueRepository}
                  onChange={(event) => setIssueRepository(event.currentTarget.value)}
                  placeholder="owner/repo"
                  autoComplete="off"
                  spellCheck={false}
                  disabled={busy}
                />
                <button type="submit" disabled={busy || !issueRepository.trim()}>
                  <Link2 size={14} aria-hidden="true" />
                  {selection.isPending ? "Checking..." : "Link issues"}
                </button>
              </div>
              <p className="repo-form-hint">
                Noodle checks <code>gh repo view</code> for WRITE, MAINTAIN, or ADMIN access. No
                token is stored. Noodle checks again on every backlog sync.
              </p>
            </form>

            {data.issue_sources.length > 0 ? (
              <ul className="repo-scope-list repo-linked-list" aria-label="Linked issue sources">
                {data.issue_sources.map((repository) => (
                  <li className="repo-scope-row" key={repository.name}>
                    <div className="repo-linked-identity">
                      <a
                        className="repo-scope-name"
                        href={repositoryURL(repository.name)}
                        target="_blank"
                        rel="noreferrer"
                      >
                        {repository.name}
                        <ExternalLink size={12} aria-hidden="true" />
                      </a>
                      <span className="repo-permission">
                        <ShieldCheck size={11} aria-hidden="true" />
                        {repository.permission} at link time
                      </span>
                    </div>
                    <div className="repo-row-actions">
                      <button
                        type="button"
                        className="repo-text-action repo-rescan-action"
                        aria-label={`Re-scan ${repository.name} open issues`}
                        disabled={busy}
                        onClick={() => handleRescan(repository.name)}
                      >
                        <RefreshCw size={12} aria-hidden="true" />
                        Re-scan
                      </button>
                      <button
                        type="button"
                        className="repo-icon-action"
                        aria-label={`Unlink ${repository.name}`}
                        title={`Unlink ${repository.name}`}
                        disabled={busy}
                        onClick={() =>
                          saveSelection(
                            {
                              repository: repository.name,
                              source: "issues",
                              enabled: false,
                            },
                            () =>
                              setNotice("Issue source unlinked. Local completion markers cleared."),
                          )
                        }
                      >
                        <Unlink size={14} aria-hidden="true" />
                      </button>
                    </div>
                  </li>
                ))}
              </ul>
            ) : (
              <div className="repo-empty-state repo-empty-linked">
                No repositories linked. Add one above to scan a repository&apos;s open issues. Issues
                already on the Project board are not added twice.
              </div>
            )}
            <div className="repo-source-footnote">
              Linked feeds scan all open issues in each repository. Completed issues are marked
              locally; use Re-scan to clear those markers. Noodle removes duplicate board issues.
              Project exclusions do not stop linked feeds. Use Unlink to stop a direct feed. Noodle
              closes the GitHub issue only after the linked pull request merges.
            </div>
          </section>
        </div>

        {(selection.error || rescan.error) && (
          <div className="repo-settings-error" role="alert">
            {selection.error?.message ?? rescan.error?.message}
          </div>
        )}
        {notice && (
          <div className="repo-settings-notice" role="status">
            {notice}
          </div>
        )}
      </div>
    </main>
  );
}
