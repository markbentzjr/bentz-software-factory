# Factory Delivery: gh-markbentzjr-kyron-17 (Recovered Evidence)

**Recovery label:** this is recovered durable evidence created after the completed Kyron work was reviewed. It is not the original contemporaneous delivery record and does not reimplement or modify Kyron target-repository work.

- Recovered order: `gh-markbentzjr-kyron-17`
- Issue: https://github.com/markbentzjr/kyron/issues/17 — closed 2027-01-01T06:07:01Z
- Repository: https://github.com/markbentzjr/kyron
- Target branch: `noodle/gh-markbentzjr-kyron-17`
- Merged implementation PR: https://github.com/markbentzjr/kyron/pull/27 — merged 2027-01-01T06:07:00Z
- Current convergence draft PR: https://github.com/markbentzjr/kyron/pull/32 — open draft, head `09d0ff618bc3e995fa0201b8eaf10aa08840003f`
- Post-rollup target `main`: `bc042ab6b306afa6d7a57308402f79b8933958f1`
- Historical exact artifact commit/tag: `701872888d3e19b15649f05bcdd067f19266c2a1` / `v2.5.2`
- Status: evidence recovered; **the historical v2.5.2 AAB is not a Play upload candidate**

## Recovery scope

Only the missing factory delivery record is recovered here. The recovery inspected the Kyron issue, merged PR #27, draft PR #32, GitHub Actions runs, the draft GitHub release, and release evidence assets. It did not edit Kyron implementation files, merge or close PR #32, upload anything to Google Play, mutate issue/project state, or run a local worktree merge.

## Implementation evidence

1. PR #27 (`release: prepare verifiable Play release package`) contains the merged release implementation: commits `90cc64d144b793b0f89f6353b21faecfcbd51893`, `dd09acd03e60b089c14e0d846d54140f5c662614`, and `701872888d3e19b15649f05bcdd067f19266c2a1`. It introduced tag-driven `.github/workflows/android-release.yml`, removed stale `.github/workflows/release.yml`, retired manual/disabled release paths, and added exact tag/version validation, versioned APK/AAB artifact names, changelog-derived notes, pinned bundletool, reproducibility comparison, signer/package/version/SDK/permission verification, checksums, machine-readable verification JSON, and an Android emulator install/upgrade gate.
2. PR #27 also added the owner-facing `play/` package: store listing, Play release notes, privacy policy, Data safety worksheet, manifest/permission audit, owner checklist, graphical assets, and validation/tests for those materials.
3. The artifact commit is an ancestor of post-rollup `main`, but `main` is 29 commits ahead of it. The owner issue-close comment at https://github.com/markbentzjr/kyron/issues/17#issuecomment-8274587068 says the existing draft 2.5.2 artifacts were built before the rollup and pack-index signing-key rotation and must not be treated as the final post-rollup Play candidate.
4. PR #32 is the narrow documentation convergence follow-up. It changes only `.artifacts/release_readiness_report.artifact.md`, `.github/RELEASE_TEMPLATE.md`, `README.md`, and `play/README.md`. It records v2.5.2 as historical/pre-rollup evidence, corrects stale upgrade-continuity wording, retires stale release-template artifact names and target-SDK/privacy claims, aligns the README with the Gradle/tag workflow, and explicitly prohibits uploading the v2.5.2 AAB to Play. It requires a fresh patch release from intended post-rollup `main` (expected `v2.5.3`, version code above 18) before any Play upload.
5. PR #32 contains no place-detail report/share UI implementation owned by gh-markbentzjr-kyron-18 and no target-SDK migration implementation owned by issue #16.

## Artifact provenance and verification evidence

### Durable GitHub evidence

- Exact release workflow run: https://github.com/markbentzjr/kyron/actions/runs/53069686371 — success for tag `v2.5.2`, head SHA `701872888d3e19b15649f05bcdd067f19266c2a1`, 2027-01-01T01:32:06Z through 01:38:40Z. Successful steps include signing-secret validation, keystore decode, pinned bundletool download, signed APK+AAB build, reproducible-AAB rebuild/compare, exact artifact verification, universal-APK generation from the exact AAB, Android 36 install/upgrade verification, checksum/notes generation, verification-workspace upload, and draft GitHub release creation.
- Draft GitHub release: https://github.com/markbentzjr/kyron/releases/tag/untagged-cf58e8538116cb9ba8d0 — still draft-only, with exactly six assets:
  - `Kyron-2.5.2-release.aab`, 6,298,580 bytes, SHA-256 `21cde242e251a363348e994ac15806d5e037e1b201060c903cb0a7ebe2d650ce`
  - `Kyron-2.5.2-release.apk`, 14,690,132 bytes, SHA-256 `66649f6e651790a806a2aa4f587b535d383208fd341cd63f7a6edd9bad92335f`
  - `Kyron-2.5.2-SHA256SUMS`, SHA-256 `fedf9a5dd6e5218d564469d7f494a1b3552b2a782b9c09d8948e423ef53b0be3`
  - `Kyron-2.5.2-release-notes.md`, SHA-256 `f43db3fab1df4b3d4975d5c1081005a5595dff60124fdc7ec68eb1f4368e23da`
  - `Kyron-2.5.2-verification.json`, SHA-256 `b6ec956c531724aaf14874dec5d0f14acee6e372c8156379c261e93d58953146`
  - `install-upgrade-verification.txt`, SHA-256 `33554956cac18eee6dbdfb924f792209888134b440ce7bba9031153bb50e1ea1`
- PR #32 checks at head `09d0ff618bc3e995fa0201b8eaf10aa08840003f` all pass: [Data Validation Gates](https://github.com/markbentzjr/kyron/actions/runs/53152839720/job/164595694444), [Kotlin Syntax Check](https://github.com/markbentzjr/kyron/actions/runs/53152839720/job/164595694408), [License Check](https://github.com/markbentzjr/kyron/actions/runs/53152839720/job/164595694413), [Security Scan](https://github.com/markbentzjr/kyron/actions/runs/53152839720/job/164595694123), and [API 36 emulator smoke](https://github.com/markbentzjr/kyron/actions/runs/53152839778/job/164595694157).
- Prior non-merging quality evidence is durable on PR #32: the [2027-01-01T07:28:15Z review](https://github.com/markbentzjr/kyron/pull/32#pullrequestreview-6581849181) identified the pre-rollup release-tag safety problem, and the [2027-01-01T14:45:02Z follow-up](https://github.com/markbentzjr/kyron/pull/32#pullrequestreview-6584019204) says that finding is resolved, all five checks pass, and no merge/issue/Play mutation occurred.

### Independent artifact spot-check performed for this recovery

On 2027-01-01 this recovery downloaded the six draft-release assets and directly checked the durable artifact claims:

- `sha256sum -c Kyron-2.5.2-SHA256SUMS` — all five entries `OK`.
- `apksigner verify --print-certs Kyron-2.5.2-release.apk` with Android build-tools 37 — V2 signer certificate SHA-256 `ed12bdebd34472bd4417e595e369df9bd0839b63d063a3c618f673d38bb851db`.
- `aapt2 dump badging Kyron-2.5.2-release.apk` — package `com.kyronapp.kyron`, versionCode `18`, versionName `2.5.2`, minSdk `29`, targetSdk `36`, and the expected nine-permission set.
- `jarsigner -verify Kyron-2.5.2-release.aab` — exit 0, `jar verified` (with expected self-signed/no-timestamp warnings for an upload key).
- `keytool -printcert -jarfile Kyron-2.5.2-release.aab` — signer `CN=Kyron Upload, O=Kyron, C=US`, SHA-256 `ED:12:BD:EB:D3:44:72:BD:44:17:E5:95:E3:69:DF:9B:D0:83:9B:63:D0:63:A3:C6:18:F6:73:D3:8B:B8:51:DB`, matching the APK signer fingerprint.
- `Kyron-2.5.2-verification.json` — `status=pass`, `errors=[]`, APK/AAB signer SHA-256 equality, package `com.kyronapp.kyron`, version `2.5.2` / code `18`, minSdk `29`, targetSdk `36`, exact nine-permission expectation, AAB SHA-256 `21cde242e251a363348e994ac15806d5e037e1b201060c903cb0a7ebe2d650ce`, canonical payload SHA-256 `749aa85f3b343783d3d30729e391aef04053f448ee9ed8471a7501b705d65511`.
- `install-upgrade-verification.txt` — Android 36 emulator installed previous v2.4.2 (`versionCode=15`), upgraded it with the universal APK generated from the exact 2.5.2 AAB, verified `versionCode=18` / `versionName=2.5.2`, observed post-upgrade process `pid=2843`, and recorded `install_upgrade=pass`.

These local commands are supplemental spot-checks. The durable audit evidence is the draft-release asset set, exact workflow run, committed verification tooling, and PR/check links above.

### External-source provenance

The Kyron release package records these authoritative references as accessed on 2027-01-01:

- Google Play Data safety guidance: https://support.google.com/googleplay/android-developer/answer/10787469?hl=en — collection/sharing definitions, SDK inclusion, service-provider and user-initiated exceptions.
- Google Play User Data policy: https://support.google.com/googleplay/android-developer/answer/10144311?hl=en — accurate Data safety and privacy-policy consistency requirements.
- Google Play app-review preparation: https://support.google.com/googleplay/android-developer/answer/9859455 — privacy policy, ads, app access, target audience/content, sensitive permissions, content rating, and Data safety requirements.
- Android 16 behavior changes for apps targeting Android 16: https://developer.android.com/about/versions/16/behavior-changes-16
- Android 16 behavior changes for all apps: https://developer.android.com/about/versions/16/behavior-changes-all
- Android 15 behavior changes: https://developer.android.com/about/versions/15/behavior-changes-15
- Google Play target API requirements: https://developer.android.com/google/play/requirements/target-sdk

This recovery did not re-audit live external health-data semantics. The applicable provenance is artifact/workflow provenance plus these Android/Play policy references.

## Quality Review

**Verdict: accept as recovered evidence for the completed release-preparation work. This is not authorization to upload the historical v2.5.2 AAB and not a maintainer merge decision for PR #32.** Every acceptance criterion has durable evidence. The central residual release-operations fact is negative but explicitly evidenced: v2.5.2 was built before the post-rollup merge and pack-index signing-key rotation, does not represent current merged `main`, and must not be uploaded to Play. A fresh patch-version tag from intended post-rollup `main` is required before any Play upload.

### Acceptance-criterion assessment

1. **Produce a reproducible signed Android App Bundle using the configured upload key, with signing secrets kept outside the repository — PASS, with the post-rollup staleness gate.** The exact v2.5.2 workflow required all four `KYRON_KEYSTORE*` secrets, decoded the keystore only into runner temporaries, built the signed AAB, rebuilt it cleanly, and compared canonical payload SHA-256 `749aa85f3b343783d3d30729e391aef04053f448ee9ed8471a7501b705d65511`. The AAB and APK share signer SHA-256 `ed12bdebd34472bd4417e595e369df9bd0839b63d063a3c618f673d38bb851db`. No keystore or password is committed. This proves the release mechanics and exact historical artifact; it does not make that pre-rollup artifact uploadable now.
2. **Align release workflows, versioning, artifact naming, and release notes; remove or clearly retire disabled/stale release paths — PASS.** PR #27 made tag-driven `android-release.yml` the supported release path, removed stale `release.yml`, enforced exact `v{versionName}` matching, added versioned artifact names, generated notes from `CHANGELOG.md`, and documented burned `v2.5.0`/`v2.5.1` tags. PR #32 corrected stale template/README/readiness wording and clearly marks manual shell/Python build scripts as legacy local-development tooling rather than release tooling.
3. **Audit the merged manifest, permissions, privacy policy, and Data safety answers against actual app behavior and third-party SDK behavior — PASS.** `play/manifest-permissions-audit.md` identifies merged package/version/SDK metadata, exact permission inventory and purposes, exported/non-exported components, backup/data-extraction scope, network behavior, and WorkManager's merged `FOREGROUND_SERVICE` permission versus the app's actual non-foreground worker behavior. `play/privacy-policy.md` and `play/data-safety.md` conservatively describe local storage, backup/export behavior, optional foreground location, inspection-source queries, GitHub region-pack downloads, Esri/OpenStreetMap tile traffic, and the absence of ads/analytics/crash-reporting SDKs in the reviewed dependency inventory. The remaining legal/policy judgment is explicitly owner-only, not missing implementation evidence.
4. **Prepare complete Play listing text and required graphical assets, and document owner-only Console steps — PASS.** `play/store-listing.md` includes title, short/full description, category/price/ads/IAP statements, contact/privacy fields and owner-fill items; `play/release-notes.txt` provides Play notes; `play/assets/` contains a 512x512 icon, 1024x500 feature graphic, and five 1080x2400 phone screenshots; `python tools/validate_play_listing.py` passed in the implementation evidence. `play/README.md` covers account/app creation, Play App Signing enrollment, privacy URL verification, declarations, internal/closed testing, pre-launch review, and human rollout decisions.
5. **Verify the exact release AAB's signature, package ID, version code, target API, and install/upgrade behavior — PASS for the exact historical v2.5.2 artifact.** The exact AAB checksum and signer were verified; the companion universal APK generated from that exact AAB installed as package `com.kyronapp.kyron`, version `2.5.2` / code `18`, targetSdk `36`, and upgraded Android 36 emulator-installed v2.4.2 (`versionCode=15`) to v2.5.2 (`versionCode=18`) with `install_upgrade=pass`. This evidence is exact but historical; a future post-rollup candidate must repeat the same gates.
6. **Do not upload or publish to Play Console without the owner's explicit request and access — PASS.** The workflow creates/updates only a draft GitHub release and contains no Play publishing step. PR #27, PR #32, the readiness report, and the owner checklist all state that no Play Console upload, submission, publication, or rollout occurred. The observed GitHub release remains draft-only.

### Check classification

- PR #32 has a complete, non-empty check rollup and all five checks pass at the reviewed head. There are no pending or unclassified failing checks on PR #32.
- PR #27's `Data Validation Gates` failure is classified as pre-existing/unrelated seed-data evidence, not introduced by release packaging: the failing step was `Validate canary completeness (if seed present)` over the 50-place seed, while the release-tooling test step passed. The same job/step had already failed on base `main` SHA `19365d641fb1dc514a391b6b53f0b1c83fe4bf3f` in run https://github.com/markbentzjr/kyron/actions/runs/49982238435. The failure is now resolved: PR #32's Data Validation Gates run passes, including canary completeness and release-pack trust-chain validation.
- PR #27's release `build` check passed, as did its emulator smoke, Kotlin syntax, license, and security checks. The exact release workflow run passed all release gates.

### Adjacent target-repository PR assessment

Open `noodle/` drafts in `markbentzjr/kyron` are #32 (`noodle/gh-markbentzjr-kyron-17`) and #33 (`noodle/gh-markbentzjr-kyron-13`). Both edit `README.md`, but the inspected patches touch different sections: #32 updates repository-layout/release-path wording, while #33 updates nationwide coverage/pack-verification wording. No overlapping section, shared release contract, or semantic conflict was found. PR #33 has an unrelated failing API 36 emulator check; that is evidence for #33's own review and does not introduce a conflict with #32's documentation-only release-evidence scope.

### Evidence durability and non-blocking concerns

- The durable proof is the GitHub draft-release asset set, workflow run, committed tooling/tests, PR review records, and check links. The `kyron-release-verification-v2.5.2` workflow workspace artifact has a 90-day retention period, so it is supplemental rather than permanent evidence.
- The v2.5.2 artifact is exact but stale relative to current post-rollup `main`. This is no longer undocumented risk: PR #32 and the readiness materials explicitly prohibit using it for Play. Treat this as a mandatory release gate, not as missing acceptance-criterion evidence.
- Emulator evidence is strong but not a physical-device matrix or Play pre-launch report. Those remain owner/next-release steps.
- Data safety answers are evidence-backed recommendations, not legal advice; the owner must make final Console declarations.
- No Play developer account, app signing enrollment, privacy-policy URL publication, declaration, review, or rollout can be completed by repository automation. Those are correctly documented as owner-only.

## Notes

This factory evidence branch intentionally contains only `factory/deliveries/gh-markbentzjr-kyron-17.md`. It must remain a non-merging draft evidence PR. Do not merge it into the factory default branch unless a maintainer explicitly changes the factory evidence-admission process.
