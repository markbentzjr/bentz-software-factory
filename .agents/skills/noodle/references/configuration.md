# Configuration Reference

Noodle reads `.noodle.toml` at project root. When no config file exists, `noodle start` uses sensible defaults.

## Minimal config

```toml
[routing.defaults]
provider = "claude"
model = "claude-opus-4-6"

[skills]
paths = [".agents/skills"]
```

## `mode`

Controls human oversight level: `auto` (full automation), `supervised` (human approves merges), `manual` (human triggers everything).

```toml
mode = "supervised"
```

## `[routing.defaults]`

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `provider` | string | `"claude"` | Agent provider (`"claude"`, `"codex"`, `"devin"`) |
| `model` | string | `"claude-opus-4-6"` | Model identifier |

## `[skills]`

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `paths` | string[] | `[".agents/skills"]` | Directories to scan for SKILL.md files |

## `[concurrency]`

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `max_concurrency` | int | `4` | Maximum concurrent agent sessions |

## `[agents.claude]`

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `path` | string | `""` | Path to Claude CLI binary |
| `args` | string[] | `[]` | Extra CLI arguments for every invocation |

## `[agents.codex]`

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `path` | string | `""` | Path to Codex CLI binary |
| `args` | string[] | `[]` | Extra CLI arguments for every invocation |

## `[agents.devin]`

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `path` | string | `""` | Path to Devin CLI binary directory |
| `args` | string[] | `[]` | Extra CLI arguments for every invocation |

## `[runtime]`

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `default` | string | `"process"` | Default runtime: `"process"`, `"sprites"`, `"cursor"`, or `"devin"` |

### `[runtime.process]`

Local process runtime. Runs agent CLIs as child processes.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `max_concurrent` | int | `4` | Maximum concurrent process sessions |

### `[runtime.sprites]`

Cloud sandboxes via sprites.dev.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `token_env` | string | `"SPRITES_TOKEN"` | Env var for Sprites API token |
| `base_url` | string | `""` | Custom API base URL |
| `sprite_name` | string | `""` | Name prefix for spawned instances |
| `git_token_env` | string | `"GITHUB_TOKEN"` | Env var for git auth |
| `max_concurrent` | int | `50` | Maximum concurrent sprite sessions |

### `[runtime.cursor]`

Cloud runtime using Cursor background agents.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `api_key_env` | string | `"CURSOR_API_KEY"` | Env var for Cursor API key |
| `base_url` | string | `""` | Custom API base URL |
| `repository` | string | `""` | Repository identifier |
| `max_concurrent` | int | `10` | Maximum concurrent Cursor sessions |

### `[runtime.devin]`

Cloud runtime using Devin Cloud sessions. Select it with `runtime.default = "devin"` or a stage runtime override. It is implemented but has not been verified end-to-end against a live Devin Cloud organization. The normal `provider = "devin"` process path uses the local Devin CLI and does not require these cloud fields.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `org_id` | string | `""` | Devin Cloud organization ID (required for cloud runtime) |
| `repository` | string | `""` | GitHub repository as `owner/repo` (required for cloud runtime) |
| `token_env` | string | `"DEVIN_API_TOKEN"` | Env var for Devin API token |
| `base_url` | string | `""` | Custom Devin API base URL |
| `platform` | string | `""` | Cloud execution platform: `linux`, `macos`, or `windows` |
| `devin_version` | string | `""` | Requested Devin version; currently not applied by the REST API |
| `max_concurrent` | int | `2` | Maximum concurrent Devin Cloud sessions |
| `max_acu_limit` | int | `0` | Optional per-session ACU limit; 0 means no explicit limit |

```toml
[runtime]
default = "devin"

[runtime.devin]
org_id = "your-org-id"
repository = "owner/repo"
token_env = "DEVIN_API_TOKEN"
```

Cloud sessions push results to a `noodle/<session-id>` branch for Noodle to merge. Use requires a valid token, org, repository, and network access.

## `[server]`

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `port` | int | `3000` | Web UI server port |
| `enabled` | bool | auto | Start server (auto-starts in interactive terminals when omitted) |

## `[adapters.<name>]`

Adapters bridge external systems into the backlog. See https://markbentzjr.github.io/noodle/concepts/adapters for the full guide.

| Field | Type | Description |
|-------|------|-------------|
| `skill` | string | Skill name this adapter extends |
| `scripts` | map | Named shell commands (`sync`, `add`, `done`, `edit`) |

```toml
[adapters.backlog]
skill = "backlog"

[adapters.backlog.scripts]
sync = "adapters/backlog-sync"
add = "adapters/backlog-add"
done = "adapters/backlog-done"
edit = "adapters/backlog-edit"
```
