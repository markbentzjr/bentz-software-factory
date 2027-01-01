# Configuration

Noodle is configured through a `.noodle.toml` file at the root of your project. When no config file exists, Noodle uses sensible defaults for all values.

## Minimal config

Most projects only need routing defaults and a skills path:

```toml
[routing.defaults]
provider = "claude"
model = "claude-opus-4-6"

[skills]
paths = [".agents/skills"]
```

## Full reference

### `mode`

Controls human oversight level.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `mode` | string | `"supervised"` | Autonomy mode: `"auto"`, `"supervised"`, or `"manual"` |

```toml
mode = "supervised"
```

---

### `[routing]`

Controls which Agent provider and model are used for skill execution.

#### `[routing.defaults]`

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `provider` | string | `"claude"` | Agent provider name: `"claude"`, `"codex"`, or `"devin"` |
| `model` | string | `"claude-opus-4-6"` (`"swe-2-1-medium"` for Devin) | Model identifier passed to the provider |
| `fallbacks` | string[] | Devin: `["swe-2-medium", "gpt-6-luna-medium"]` | Ordered fallback models; Devin role routes are generated from Models page selections |

```toml
[routing.defaults]
provider = "claude"
model = "claude-opus-4-6"
```

For Devin, SWE models share a two-session capacity pool and GPT-6 Luna has a
separate two-session pool. Noodle defers dispatch when a pool is full or
rate-limited. Each role tries its own fallback chain when its primary pool is
unavailable, then waits for the earliest reset if every model in that role's
chain is cooling down. These limits cover sessions launched by one Noodle
project, not other sessions using the same Devin account.
If the provider message omits its reset time, Noodle uses a 15-minute estimate
and marks the cooldown as estimated in the dashboard.
For Devin, use the Models page to assign a primary model to the Scheduler and
each of AI 1-4. Every role gets an independent fallback order, saved under
`.noodle/model-assignments.json`. New stages without an explicit model bind to
a free AI role and use that role's route. The Scheduler uses its own route.
Noodle persists the assigned role and model at dispatch; active sessions and
explicitly pinned stage models remain unchanged by later settings edits.

### `[skills]`

Configures where Noodle discovers skill definitions.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `paths` | string[] | `[".agents/skills"]` | Directories to scan for SKILL.md files |

```toml
[skills]
paths = [".agents/skills"]
```

---

### `[concurrency]`

Controls parallel execution limits.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `max_concurrency` | int | `4` | Maximum number of concurrent agent sessions |

```toml
[concurrency]
max_concurrency = 4
```

::: warning Cost
Each agent consumes tokens independently. `max_concurrency = 4` means up to four concurrent API sessions. Start with `max_concurrency = 1` or `2` while you're learning the system, then scale up once you've seen the cost per session on your workload.
:::

---

### `[agents]`

Configures paths and arguments for agent CLI binaries. Each sub-table names a provider.

#### `[agents.claude]`

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `path` | string | `""` | Path to the Claude CLI binary or directory |
| `args` | string[] | `[]` | Additional CLI arguments passed on every invocation |

```toml
[agents.claude]
path = "~/.claude"
args = ["--dangerously-skip-permissions", "--verbose"]
```

#### `[agents.codex]`

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `path` | string | `""` | Path to the Codex CLI binary or directory |
| `args` | string[] | `[]` | Additional CLI arguments passed on every invocation |

```toml
[agents.codex]
path = "~/.codex"
args = ["--full-auto"]
```

#### `[agents.devin]`

The Devin provider runs the local Devin CLI/Desktop agent through `devin acp`. Requires the Devin CLI to be installed and signed in.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `path` | string | `""` | Directory containing the Devin CLI executable |
| `args` | string[] | `[]` | Additional CLI arguments passed on every invocation |

```toml
[agents.devin]
path = ""
args = []
```

---

### `[runtime]`

Controls which runtime executes agent sessions and per-runtime settings.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `default` | string | `"process"` | Default runtime kind: `"process"`, `"sprites"`, `"cursor"`, or `"devin"` |

```toml
[runtime]
default = "process"
```

#### `[runtime.process]`

Local process runtime. Runs agent CLIs as child processes on the host machine.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `max_concurrent` | int | `4` | Maximum concurrent process sessions |

```toml
[runtime.process]
max_concurrent = 4
```

#### `[runtime.sprites]`

Cloud runtime using [Sprites](https://sprites.dev) sandboxed environments.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `token_env` | string | `"SPRITES_TOKEN"` | Environment variable name for the Sprites API token |
| `base_url` | string | `""` | Custom API base URL (leave empty for default) |
| `sprite_name` | string | `""` | Name prefix for spawned sprite instances |
| `git_token_env` | string | `"GITHUB_TOKEN"` | Environment variable name for the Git token used by sprites |
| `max_concurrent` | int | `50` | Maximum concurrent sprite sessions |

```toml
[runtime.sprites]
token_env = "SPRITES_TOKEN"
base_url = ""
sprite_name = "noodle-dev"
git_token_env = "GITHUB_TOKEN"
max_concurrent = 50
```

#### `[runtime.devin]`

Devin Cloud runtime. Dispatches sessions to [Devin Cloud](https://devin.ai) through the Devin API. Requires a valid Devin API token, org ID, and repository.

::: warning Verification status
Implemented but not verified end-to-end against a live Devin Cloud organization. Treat it as experimental and prefer local Devin ACP through the `process` runtime until verified in your org.
:::

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `org_id` | string | `""` | Devin Cloud organization ID (required) |
| `repository` | string | `""` | Repository Devin Cloud sessions run against (required) |
| `token_env` | string | `"DEVIN_API_TOKEN"` | Environment variable name for the Devin API token |
| `base_url` | string | `""` | Custom API base URL (leave empty for default) |
| `platform` | string | `""` | Devin platform selector |
| `devin_version` | string | `""` | Devin Cloud product version (not a local model slug) |
| `max_concurrent` | int | `4` | Maximum concurrent Devin Cloud sessions |
| `max_acu_limit` | int | `0` | ACU budget cap for Devin Cloud sessions |

```toml
[runtime.devin]
org_id = "your-devin-org-id"
repository = "your-org/your-repo"
token_env = "DEVIN_API_TOKEN"
max_concurrent = 4
```

---

### `[server]`

Controls the web UI server.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `host` | string | `"127.0.0.1"` | Network interface address to bind. Use `"0.0.0.0"` to allow devices on the LAN to connect |
| `port` | int | `3000` | Port for the web UI server |
| `enabled` | bool | `true` | Whether to start the server. When omitted, the server starts automatically |

```toml
[server]
host = "127.0.0.1"
port = 3000
enabled = true
```

Binding to `0.0.0.0` exposes the web UI and its control API to reachable devices on your network. The server does not require authentication, so use this only on a trusted LAN.

---

### `[adapters.<name>]`

Adapters bridge external systems (issue trackers, project boards) into Noodle's backlog. Each adapter is a named table mapping a skill to a set of shell scripts.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `skill` | string | — | Skill name this adapter extends |
| `scripts` | map | — | Named shell scripts the adapter invokes |

The default config includes a `backlog` adapter:

```toml
[adapters.backlog]
skill = "backlog"

[adapters.backlog.scripts]
sync = "my-adapters/backlog-sync"
done = "my-adapters/backlog-done"
```

Scripts are executed relative to the project root. Each script receives structured input on stdin and must produce structured output on stdout. See the [backlog skill docs](/concepts/skills) for the expected interface.

## Common configurations

### Local development with Claude

Minimal setup for a single developer using Claude as the Agent provider:

```toml
mode = "supervised"

[routing.defaults]
provider = "claude"
model = "claude-opus-4-6"

[skills]
paths = [".agents/skills"]

[agents.claude]
path = "~/.claude"

[concurrency]
max_concurrency = 2
```

### Cloud execution with Sprites

Scale out with cloud sandboxes while keeping a local fallback:

```toml
[routing.defaults]
provider = "claude"
model = "claude-opus-4-6"

[runtime]
default = "sprites"

[runtime.sprites]
sprite_name = "my-project"
max_concurrent = 20

[runtime.process]
max_concurrent = 2
```

### Defaults-only routing

Set a single project-wide default provider and model:

```toml
[routing.defaults]
provider = "claude"
model = "claude-opus-4-6"
```
