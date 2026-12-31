# Factory Delivery: gh-markbentzjr-kyron-20

- Issue: https://github.com/markbentzjr/kyron/issues/20
- Repository: https://github.com/markbentzjr/kyron
- Branch: noodle/gh-markbentzjr-kyron-20
- Draft PR: https://github.com/markbentzjr/kyron/pull/24
- Status: delivered

## Evidence Provenance

| Claim | Authoritative source and access | Scoped object | What the source establishes |
|---|---|---|---|
| ND explicit-zero shape | `https://fims.doh.nd.gov/Web/Inspection/PublicInspectionSearch.aspx`, search POST with begin/end date `01/01/2015`, probed 2026-12-31 UTC; repeated for `01/01/2015` through `01/07/2015` | North Dakota public Food Safety 5.x search response | Both probes returned the `MainContent_gvInspections_gvInspections` results grid containing `There are no records to display`, with zero parseable rows and no numeric record-count summary. The extracted one-day grid is committed in the target repository as `harvest/sfi/testdata/nd_zero_results_grid.html`; the one-week grid was byte-identical. |
| WY explicit-zero shape | `https://wda.safefoodinspection.com/Inspection/PublicInspectionSearch.aspx`, search POST with begin/end date `01/01/2015`, probed 2026-12-31 UTC | Wyoming public Food Safety 5.x search response | The response returned the same grid-scoped explicit-empty row, zero parseable rows, and no numeric record-count summary. The extracted grid is committed in the target repository as `harvest/sfi/testdata/wy_zero_results_grid.html`. |
| Initial portal shells are distinguishable | Initial unauthenticated GETs to the same ND and WY portal URLs, probed 2026-12-31 UTC before the search POSTs | Public portal shell before a search is submitted | The shell responses did not contain the `gvInspections` results grid, the empty-row text, or a numeric record-count summary, so they remain invalid/retryable rather than being misread as legitimate zero-result windows. |

## Verification

- `python -m unittest harvest.sfi.test_sfi_fetch harvest.sfi.test_sfi_parse tools.coverage.test_coverage_pipeline tools.test_android_release_workflow tools.test_decode_release_keystore -v` — PASS, 32 tests
- `python C:/tmp/verify_sfi_zero_shape.py` — PASS: captured ND/WY initial GET shells invalid (`records_found=None`); captured ND/WY explicit-zero responses valid (`rows=0`, `records_found=0`, no count summary), including ND `2015-01-01..2015-01-07`; committed ND/WY fixtures recognized as explicit zero
- `python -m compileall -q harvest/sfi tools/coverage` — PASS
- `python tools/coverage/coverage_pipeline.py gate` — PASS: 50 states + D.C., 70 sources, registry vocabularies and `Regions.kt` lockstep valid
- `python tools/validate_pathdata.py app/src/main/res` — PASS: 29 files, 34 paths, 0 malformed
- `python tools/validate_seed.py app/src/main/assets/places_seed_geocoded.json` — PASS: 50 places, gate groups G1-G6 clean
- GitHub Actions CI run 52907670122 — Kotlin Syntax Check, License Check, and Security Scan PASS; Manual Build skipped; Data Validation Gates failed only in the pre-existing canary step documented below
- GitHub Actions emulator-smoke run 52907670131 — PASS; assembled the debug APK, launched the app on the emulator, and verified the app process remained alive
- `git diff --check origin/main...HEAD` — PASS
- `git push origin noodle/gh-markbentzjr-kyron-20` — PASS, branch advanced from `f5f882d` to `5750448`

## Notes

The existing target-repository branch and draft PR were reused. Incremental commit `5750448` corrects the quality rejection by recognizing the real ND/WY explicit-zero grid shape, recording `records_found=0`, and covering zero-row completion/detail-error rejection with committed live-shape fixtures. Failed or malformed responses remain retryable, and invalid resumed responses still cannot overwrite saved search pages. Target-repository changes remain limited to the SFI fetcher/parser, focused tests, and fixtures; kyron-18 UI scope and kyron-21 Wyoming registry scope were not touched.

Live portal evidence is limited to bounded search probes; no full portal harvest was run. `python tools/canary_gate.py app/src/main/assets/places_seed_geocoded.json tools/canaries.json` still fails with 139 missing/search canaries over the checked-in 50-place seed. The seed, canary data, and gate are unchanged by the PR, and `main` CI run 49982238435 has the same failure, so this is a pre-existing baseline data issue. A full manual Android build was not run locally because the `$HOME/kyron-build` prerequisite tree is unavailable, but no Android app files changed and CI assembled the debug APK. The PR body was updated with implementation details, verification, and provenance. The PR remains draft and unmerged; review, merge, issue closure, and Project completion are left to the normal factory/maintainer flow.
