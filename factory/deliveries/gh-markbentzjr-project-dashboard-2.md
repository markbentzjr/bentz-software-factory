# Factory Delivery: gh-markbentzjr-project-dashboard-2

- Issue: https://github.com/markbentzjr/project-dashboard/issues/2
- Repository: https://github.com/markbentzjr/project-dashboard
- Branch: noodle/gh-markbentzjr-project-dashboard-2
- Draft PR: https://github.com/markbentzjr/project-dashboard/pull/4
- Status: delivered

## Verification

- Existing branch/PR recovery inspection — `noodle/gh-markbentzjr-project-dashboard-2` and draft PR #4 already existed at commit `d90fe12ffae1956bb1816471f525fe604a84d039`; the tracked working tree was clean and matched origin. No implementation corrections were needed after comparing the branch with the issue, design spec, implementation plan, EMC GUI standard, and acceptance criteria.
- EMC asset inspection — controller `tokens.py`, `dark.qss`, `widgets.py`, and all four EMC logo files hash-match the supplied EMC GUI skill assets verbatim.
- `printf '\n' | cmd //c setup.bat` from `desktop/engineering_progress_controller` — initial idempotent setup created `.venv`, installed pinned dependencies, and completed with `35 passed in 7.95s` (including real loopback Node service smoke tests).
- Repeat `printf '\n' | cmd //c setup.bat` from `desktop/engineering_progress_controller` — idempotent rerun left dependencies already satisfied and completed with `35 passed in 8.63s`.
- `npm test` from `lan` — Node server tests `7 passed`; Vitest `25 passed`.
- `npm run build` from `lan` — `tsc --noEmit` passed; Vite production build completed.
- `npm test` from `worker` — `26 passed`.
- `npm run build` from `worker` — TypeScript build passed.
- `npm audit --audit-level=high` from `lan` — `found 0 vulnerabilities`.
- `npm audit --audit-level=high` from `worker` — `found 0 vulnerabilities`.
- Direct real-process unmanaged-listener probe using temporary synthetic data and a real Node server on `127.0.0.1:4173` — controller reported `UNMANAGED`, refused Stop, did not terminate the unmanaged process, and cleanup left port 4173 closed.
- Port 4173 cleanup probe after the pytest smoke tests and unmanaged-listener probe — closed.
- `git diff --check main...HEAD` in the target clone — passed.
- `git push origin noodle/gh-markbentzjr-project-dashboard-2` — `Everything up-to-date`; PR #4 remains open as a draft at the same commit, and issue #2 remains open.
- Visible desktop walkthrough evidence from the prior same-commit factory attempt was inspected and reused rather than repeated: `%TEMP%\emc-controller-walkthrough\evidence\walkthrough-matrix.md` plus captures `01-initial-stopped.png` through `08-empty-stopped.png`. The matrix identifies commit `d90fe12`, the normal Start launcher, visible Windows desktop automation, isolated synthetic `LOCALAPPDATA`, populated synthetic snapshot data, close/reopen persistence, managed Stop, and the empty-snapshot unavailable-data state. Captures `03-running.png`, `04-dashboard-populated.png`, `05-reopened-running.png`, and `07-empty-unavailable.png` were visually checked in this recovery session.

## Notes

The prior factory attempt's implementation was complete, so this recovery session made no target-repository code changes. It independently reran the verification, added the direct real-process unmanaged-listener result to the draft PR body, and reused the existing same-commit visible-walkthrough evidence.

Remote `main` contains only agent-configuration documents. As explained in the draft PR, the branch therefore contains the reconstructed loopback dashboard/server/workbook-normalization baseline commit `f178510` plus the desktop controller commit `d90fe12`; reviewers should explicitly review that ported baseline.

The PR remains draft and unmerged. The issue remains open. Production data remains unavailable until a separately approved company authentication proxy and host configuration exist. The operator must build `lan` before first controller use as documented in the controller README.

## Quality Review

**Verdict: ACCEPT.** This is a quality-gate assessment only: draft PR #4 was not merged, issue #2 was not closed, and no GitHub Project item was changed.

Reviewed against issue #2 and draft PR #4 at `d90fe12ffae1956bb1816471f525fe604a84d039`. Evidence inspected included the delivery record, issue body, PR body/file list/commit metadata, controller design and plan, the controller service/UI/settings/path/setup/launcher implementation, the loopback Node server, the local refresh/snapshot baseline, committed tests and synthetic fixtures, GitHub check/Actions state, the visible-walkthrough matrix and captures, and the target repository's open PR list.

### Acceptance assessment

- **Start and health gating — pass.** `service.py` launches the Node entry point directly with `HOST=127.0.0.1`, `PORT=4173`, and the selected `DASHBOARD_DATA_DIR`; `snapshot()` reports `RUNNING` only after the bounded `/api/health` probe returns HTTP 200 with `{"status":"ok"}`. The committed real-process smoke tests and this review's independent controller runs confirm the behavior.
- **Close/reopen and managed Stop — pass.** The close path does not stop Node, the detached process persists across controller object/window recreation, and Stop requires both the persisted PID record and a Node command line matching the same dashboard server entry point. The same-commit visible walkthrough shows the normal launcher, close/reopen persistence, and managed Stop; the smoke test independently recreates the controller and stops the same PID.
- **Stale, mismatched, unmanaged, missing-prerequisite, and failed-start safety — pass.** Committed tests cover stale/missing PIDs, mismatched or non-Node command lines, PID records for other servers, access-denied/unverifiable processes, termination races, missing Node/build/data directory, duplicate unhealthy managed processes, and early process exit. This review also reran a real unmanaged-listener probe: the controller reported `UNMANAGED`, refused Stop, preserved the unmanaged Node PID, and left port 4173 closed after cleanup.
- **Loopback-only operation — pass for the controller path.** The controller explicitly overrides any inherited `HOST` with `127.0.0.1`; a live managed-service `netstat` probe in this review showed only `TCP 127.0.0.1:4173 ... LISTENING` and no wildcard listener. The server defaults to loopback and has no service-control HTTP endpoint.
- **Empty snapshot behavior — pass.** The empty-directory smoke test proves health and the page remain available while the manifest returns 404; the visible capture `07-empty-unavailable.png` shows the dashboard's unavailable-data state with a retry affordance.
- **Synthetic-data constraint — pass.** Verification used committed generated synthetic workbook fixtures and temporary normalized directories. No production workbook, production snapshot, credential, tenant identifier, or source-workbook write was found in the reviewed implementation or evidence.
- **EMC launcher/theme and persistence — pass.** `requirements.txt` pins `PySide6==6.11.0`; `tokens.py`, `dark.qss`, `widgets.py`, and all four EMC logo files hash-match the supplied EMC GUI skill assets exactly. The launcher uses `pythonw.exe`; the setup script is idempotent in practice. Settings, PID metadata, and logs resolve under `%LOCALAPPDATA%\EMCEngineeringProgressController` with tests preventing repository-local persistence.

### Independent verification performed in this review

- `python -m pytest -q` in `desktop/engineering_progress_controller` — `35 passed in 9.95s`, including real loopback Node smoke tests.
- Repeat `printf '\n' | cmd //c setup.bat` — dependencies already satisfied, `35 passed in 9.60s`, setup completed.
- `npm test` in `lan` — Node server tests `7 passed`; Vitest `25 passed`.
- `npm run build` in `lan` — TypeScript check and Vite production build passed.
- `npm test` in `worker` — `26 passed`.
- `npm run build` in `worker` — TypeScript build passed.
- `npm audit --audit-level=high` in both `lan` and `worker` — `found 0 vulnerabilities` in each.
- Direct real-process unmanaged-listener probe — passed as described above.
- Direct managed-listener probe — only loopback `127.0.0.1:4173` listened while the controller-managed service was healthy; cleanup closed the port.
- `git diff --check origin/main...HEAD` in the target clone — passed.
- Post-verification port inspection — port 4173 closed.

### Check classification

`gh pr checks 4` reports `no checks reported on the 'noodle/gh-markbentzjr-project-dashboard-2' branch`; the repository Actions API reports `total_count: 0` workflows, and no default-branch runs exist. There are therefore no failing or pending PR checks to classify. The absence of CI is not treated as success; the committed tests plus the independent local/runtime evidence above carry the quality decision.

### Adjacent PR assessment

The target repository now has two open draft PRs whose head branches start with `noodle/`: this delivery's PR #4 (`noodle/gh-markbentzjr-project-dashboard-2` → `main`) and sibling PR #5 (`noodle/gh-markbentzjr-project-dashboard-3` → `noodle/gh-markbentzjr-project-dashboard-2`, "Auto-discover OneDrive workbook copies"). PR #5 appeared after the first pass of this review; it was re-assessed on retry. PR #5 is a declared stack child: its base is this PR's head branch, its own delivery record and quality review document the stack, and its diff contains only issue-#3 controller changes. File overlap with PR #4 (`settings.py`, `main_window.py`, `README.md`, controller tests) is intentional stacking on files PR #4 introduces, not a semantic conflict; PR #5's changes are additive to the controller. Correct merge order is PR #4 first, then PR #5 (GitHub will retarget #5 to `main` after #4 merges). No unresolved overlap or blocking conflict for this delivery.

### Baseline and scope assessment

The PR is large (84 files, 16,849 additions) because remote `main` contains only agent-configuration documents. Commit `f178510` is the disclosed reconstructed loopback dashboard/server/workbook-normalization baseline, and commit `d90fe12` is the controller. The added files are confined to the controller, the required `lan`/`worker` baseline, their tests/fixtures, documentation, and ignore rules; no unrelated auto-discovery, Rust, SharePoint/Graph, production-data, or service-installation scope was found. The baseline provenance cannot be independently compared with the missing local uncommitted source, so explicit maintainer review of that ported baseline remains a merge-time risk, but it is disclosed and necessary rather than hidden unrelated scope.

### Non-blocking concerns

- The visible-walkthrough evidence is stored under the verification host's `%TEMP%` rather than attached as a durable PR artifact. The matrix and captures `01`, `03`, `04`, `05`, `06`, and `07` were inspected in this review and are supplemental to committed automated evidence; archiving or attaching them before maintainer review would improve long-term auditability.
- Process ownership implements the accepted PID-plus-command-line design but does not record/compare process creation time. Mismatched reused PIDs are protected by tests; the residual edge is exact PID reuse into another Node process with the identical server command line. Adding `create_time` to the PID record would be prudent hardening, but the accepted design as written is implemented.
- The setup and Start batch files intentionally deviate from byte-verbatim EMC templates to add short-path handling, absolute paths, and a Python-version guard. Required EMC behavior was verified; keep the deviation deliberate when the canonical template evolves.
- The target repository currently has no CI workflows, so future regressions depend on local verification until CI is added separately.
