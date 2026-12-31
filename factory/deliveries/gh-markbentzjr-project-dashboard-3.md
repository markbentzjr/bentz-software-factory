# Factory Delivery: gh-markbentzjr-project-dashboard-3

- Issue: https://github.com/markbentzjr/project-dashboard/issues/3
- Repository: https://github.com/markbentzjr/project-dashboard
- Branch: noodle/gh-markbentzjr-project-dashboard-3
- Draft PR: https://github.com/markbentzjr/project-dashboard/pull/5
- Status: delivered

## Verification

- `python -m pytest -q` from `desktop/engineering_progress_controller` — `49 passed` (includes real loopback Node service smoke tests after building `lan` and `worker`).
- `printf '\n' | cmd //c setup.bat` from `desktop/engineering_progress_controller` — created `.venv`, installed pinned requirements, and completed with `49 passed`.
- `npm ci --prefix lan` — completed; `found 0 vulnerabilities`.
- `npm ci --prefix worker` — completed; `found 0 vulnerabilities`.
- `npm run build --prefix lan` — `tsc --noEmit` passed; Vite production build completed.
- `npm run build --prefix worker` — TypeScript build passed.
- `npm test --prefix lan` — Node server tests `7 passed`; Vitest `25 passed`.
- `npm test --prefix worker` — `26 passed`.
- `git diff --check` in the target clone — passed.

## Notes

The implementation is stacked on `noodle/gh-markbentzjr-project-dashboard-2` / draft PR #4 because remote `main` contains only agent-configuration documents and does not yet include the Windows controller from issue #2. Draft PR #5 therefore targets the issue #2 branch and contains only the issue #3 controller changes.

Workbook discovery is local-filesystem only under immediate `OneDrive*` folders in the user profile. It matches only `EMC Open Jobs.xlsm` and `Rainbow Chart III.xlsm` case-insensitively, deduplicates resolved paths, saves unique candidates, and never chooses among duplicates. Valid saved paths skip discovery. Missing or ambiguous copies leave **Start service** disabled with status text; per-workbook Browse remains the manual fallback. No Graph, SharePoint REST, OAuth, arbitrary drive scans, or workbook writes were added.

The PR remains draft and unmerged. Issue #3 remains open for Noodle/Project state handling.
