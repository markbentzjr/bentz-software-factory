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

Runs the local Devin CLI/Desktop agent through `devin acp`. Requires the Devin CLI to be installed and signed in.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `path` | string | `""` | Directory containing the Devin CLI executable |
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

Devin Cloud runtime. Dispatches sessions through the Devin Cloud API. Implemented but not verified end-to-end against a live Devin Cloud organization; prefer the local Devin ACP provider through the `process` runtime unless you have verified cloud dispatch in your org.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `org_id` | string | `""` | Devin Cloud organization ID (required) |
| `repository` | string | `""` | Repository sessions run against (required) |
| `token_env` | string | `"DEVIN_API_TOKEN"` | Env var for Devin API token |
| `base_url` | string | `""` | Custom API base URL |
| `platform` | string | `""` | Devin platform selector |
| `devin_version` | string | `""` | Devin Cloud product version |
| `max_concurrent` | int | `2` | Maximum concurrent Devin Cloud sessions |
| `max_acu_limit` | int | `0` | ACU budget cap |

## `[server]`

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `port` | int | `3000` | Web UI server port |
| `enabled` | bool | auto | Start server (auto-starts in interactive terminals when omitted) |

## `[adapters.<name>]`

Adapters bridge external systems into the backlog. See https://poteto.github.io/noodle/concepts/adapters for the full guide.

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
