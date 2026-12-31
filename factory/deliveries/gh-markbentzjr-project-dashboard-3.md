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

## Quality Review

**Verdict: Accept** (2026-12-31, quality stage gh-markbentzjr-project-dashboard-3-1-quality)

### Evidence / provenance

- Reviewed draft PR https://github.com/markbentzjr/project-dashboard/pull/5 against issue #3 acceptance criteria. PR is draft, targets `noodle/gh-markbentzjr-project-dashboard-2` (stacked on draft PR #4), head `noodle/gh-markbentzjr-project-dashboard-3`.
- Independently reproduced verification: cloned the PR head into `factory-repos/project-dashboard`, ran `npm ci`/`npm run build` for `lan` and `worker`, then `python -m pytest -q` from `desktop/engineering_progress_controller` — **49 passed**, matching the delivery record including the two real loopback Node service smoke tests.
- `statusCheckRollup` is empty — the repo has no CI checks configured, so there are no failing or pending checks to classify. Local reproduction is the verification evidence and it is durable (committed tests + reproducible commands).

### Acceptance criteria check

- Discovery runs off the UI thread: `ThreadPoolExecutor(max_workers=1)` + 50 ms `QTimer` poller in `main_window.py`; proven by `test_workbook_discovery_does_not_block_window_creation`.
- Exact-name, case-insensitive matching with dedup: `filename.casefold() != expected_name` in `workbooks.py::_find_workbook_candidates`; candidates deduplicated by `os.path.normcase`d resolved key.
- Ambiguity never auto-selects: `AMBIGUOUS`/`MISSING` resolutions carry `path=None`; `configured_workbook_paths_are_valid` keeps **Start service** disabled; status text reports counts. Covered by `test_ambiguous_workbooks_keep_start_disabled_and_show_status` and `test_missing_workbooks_keep_start_disabled_and_show_status`.
- Saved valid paths skip redundant search: early return in `_start_workbook_discovery` plus `searched=False` path in `resolve_workbook_paths`; proven by `test_valid_saved_workbook_paths_skip_discovery` and `test_saved_workbook_paths_are_preferred_without_search`.
- Safety constraints hold: `os.walk` only, `followlinks=False`, roots limited to immediate `OneDrive*` directories under the profile; no Graph/OAuth/SharePoint, no arbitrary drive scans, no workbook writes anywhere in the diff. Browse fallback rejects non-matching filenames.
- Settings persistence is atomic (temp-file write already in `settings.py`) and Browse now merges via `dataclasses.replace` so it cannot clobber concurrently discovered paths; the discovery serial guard discards stale results after manual Browse.

### Adjacent-PR assessment

- Only other open `noodle/` draft PR is #4 (`noodle/gh-markbentzjr-project-dashboard-2`), which is the declared base of #5. File overlap (`settings.py`, `main_window.py`) is intentional stacking, not a conflict; #5's diff contains only issue-#3 changes. #4 must merge first for #5 to land cleanly on `main`.

### Non-blocking concerns

- `os.walk(onerror=lambda _error: None)` silently swallows permission errors; a denied subdirectory could downgrade an ambiguous set to a single candidate and auto-select it. Low likelihood under OneDrive roots; a logged warning would be nicer but is not required.
- `_one_drive_roots` uses a `startswith("onedrive")` prefix match, so folders like `OneDriveAnything` qualify — this matches the issue's literal `OneDrive*` wording.
- The stacked base means merging #5 before #4 would target the wrong branch; maintainer should sequence #4 → #5.
