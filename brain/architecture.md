# Architecture

- The umbrella directory is the factory project root. Noodle runtime state, root `brain/`, factory delivery records, and future target-repo workspaces belong here.
- `noodle/` contains the Noodle orchestrator implementation and its own self-development brain. Do not treat it as the factory backlog project.
- `.noodle.toml` at the umbrella root configures Noodle on port `8771`, `mode = "auto"`, and skills from `noodle/.agents/skills`.
- Agents run locally through the signed-in Devin CLI using provider `devin`, model `swe-2-1-max`, and the `process` runtime. Devin Cloud runtime support exists in the codebase but is not the factory default.
- The scheduler backlog is GitHub Projects v2 project `2` owned by `markbentzjr` (`Software Factory`). `noodle/adapters/github_projects.go` syncs board items and writes completion back to the board. Sync results are cached for five minutes in `.noodle/cache/github-projects-sync.json` so the loop does not exhaust the GitHub API; successful mutating adapter operations invalidate that cache.
- Actionable Factory Stages are `Inbox`, `Ready`, and `Rework`. Priority ordering is explicit Priority first, then `Rework`, `Ready`, `Inbox`, preserving board order within a stage.
- Cross-repository implementation orders use the `factory-issue` task type. Agents clone target repos under `factory-repos/`, implement issue acceptance criteria, push a `noodle/<order-id>` branch, and open or update a draft PR.
- Agents never merge target-repo PRs, close target issues manually, or update the GitHub Project item directly. The Noodle loop marks the Project item Done after the full order pipeline completes.
- `factory/deliveries/<order-id>.md` is the local audit record for each delivery. Quality reviews use that record to find and review the draft PR, inspect target-repository checks and adjacent draft PRs, and append their verdict/evidence/provenance assessment to the same record.
