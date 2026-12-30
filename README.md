# Noodle (markbentzjr edition)

Skill-based agent orchestration. Built in Go.

This is a fork of [poteto/noodle](https://github.com/poteto/noodle) by Lauren Tan, maintained at [markbentzjr/noodle](https://github.com/markbentzjr/noodle). It adds support for [Devin](https://devin.ai) as an agent provider:

- **Devin CLI/Desktop** as a local agent provider (`provider = "devin"`), alongside Claude and Codex.
- **Devin Cloud** as a runtime (`runtime.default = "devin"` or a stage `runtime` override), dispatching sessions through the Devin Cloud API. This is implemented but requires a valid Devin API token, org ID, and repository to use; it has not been verified end-to-end against a live Devin Cloud org.

All upstream contracts are unchanged: the binary is still `noodle`, configuration still lives in `.noodle.toml` and `.noodle/`, and `NOODLE_*` environment variables behave as before.

## Install

There are no prebuilt releases for this fork. Build from source:

```sh
git clone https://github.com/markbentzjr/noodle.git
cd noodle
pnpm install
pnpm build   # produces ./bin/noodle
```

Then give this to your agent:

```md
Install Noodle and set up this project. Follow the instructions at
https://raw.githubusercontent.com/markbentzjr/noodle/main/INSTALL.md
```

Or follow the [getting started guide](https://markbentzjr.github.io/noodle/getting-started) to set up manually.

## Docs

Full documentation lives at [markbentzjr.github.io/noodle](https://markbentzjr.github.io/noodle/).

## Contributing

```sh
pnpm build    # build
pnpm check    # lint + test + vet
```

## Attribution

Noodle was created by [Lauren Tan (poteto)](https://github.com/poteto). See [LICENSE](LICENSE) for the MIT license and upstream copyright.
