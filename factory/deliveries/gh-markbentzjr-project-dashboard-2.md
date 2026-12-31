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
