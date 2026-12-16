# Code Validation Modes & Reference Guide

This document describes all static analysis modes, test suites, formatting tools, and troubleshooting patterns available within the repository.

## Static Analysis Modes (`lint.js`)

Each mode runs its `make lint-<mode>` target from `GNUmakefile` (`eslint` runs `lint-scripts`), and `all` runs `make lint`, which CI runs too. With `--fix`, `make fmt` (or the mode's `fmt-<target>`) runs first. The tools read their configuration from the repository root: `.golangci.yml`, `eslint.config.js`, `.prettierrc.json`, `.markdownlint.jsonc`, `cspell.json`, `.gitleaks.toml`, `.shellcheckrc` and `.editorconfig` (shfmt). The tools themselves come from the Nix dev shell (`.dev/flake.nix`), or `nix develop ./.github/workflows#lint` for just the lint tools, which is what CI uses. Their versions follow the flake locks, and `make lint-flake-lock` keeps the two locks on the same nixpkgs.

| Mode            | Make target          | Description                                                      | Fix Supported            |
| :-------------- | :------------------- | :--------------------------------------------------------------- | :----------------------- |
| `all`           | `lint`               | Executes all static analysis suites                              | Yes (`make fmt`)         |
| `terraform`     | `lint-terraform`     | `terraform fmt -check` over the Terraform files git would commit | Yes (`fmt-terraform`)    |
| `actionlint`    | `lint-actionlint`    | Validates GitHub Actions workflow YAML files                     | No                       |
| `eslint`        | `lint-scripts`       | Lints JavaScript and MJS files                                   | No                       |
| `shellcheck`    | `lint-shellcheck`    | Lints the shell scripts git tracks, and `.envrc`                 | No                       |
| `shfmt`         | `lint-shfmt`         | Validates shell script layout (options in `.editorconfig`)       | Yes (`fmt-shfmt`)        |
| `prettier`      | `lint-prettier`      | Checks the formatting of JS, TS, JSON, YAML and Markdown files   | Yes (`fmt-prettier`)     |
| `markdownlint`  | `lint-markdownlint`  | Enforces Markdown structure rules                                | Yes (`fmt-markdownlint`) |
| `golangci-lint` | `lint-golangci-lint` | Go static analysis of the root module                            | Yes (`fmt-go`)           |
| `tests`         | `lint-tests`         | Go static analysis of the `test/` module (with the `e2e` tag)    | No                       |
| `gitleaks`      | `lint-gitleaks`      | Scans the files git would commit for hardcoded credentials       | No                       |
| `cspell`        | `lint-cspell`        | Verifies spelling against `.cspell/project-words.txt`            | No                       |

The suites check only the files git would commit: tracked or new, but not gitignored. That is what CI's checkout has, so a local run reports what CI reports, and gitignored notes or secrets (like `plans/current.md` or `infra/github/release_app.auto.tfvars.json`) never fail it. Prettier and cspell read `.gitignore` themselves. The markdownlint, terraform, shellcheck and shfmt targets get the file list from git, and gitleaks scans a copy of those files. ESLint keeps its own `ignores` in `eslint.config.js`, which cover the gitignored JavaScript (`node_modules`, `dist`).

## Test Suites (`test.js`)

The test suite wraps `.github/workflows/scripts/test.sh` and supports the following modes:

| Mode               | Description                                                                | Command Executed                                                              |
| :----------------- | :------------------------------------------------------------------------- | :---------------------------------------------------------------------------- |
| `unit`             | Runs Go unit tests across root modules (default)                           | `gotestsum` with coverage                                                     |
| `compile`          | Verifies test binaries compile cleanly                                     | `go test -c` in `test/`                                                       |
| `workflow-scripts` | Runs Node unit tests for workflow automation                               | `node --test .github/workflows/scripts/tests/**/*.test.js`                    |
| `agent-scripts`    | Runs Node unit tests for agents, hooks, and skills                         | `node --test agent-scripts/**/*.test.js .gemini/skills/**/tests/**/*.test.js` |
| `acc`              | Runs standard acceptance tests (requires credentials)                      | `make testacc`                                                                |
| `acc-relay`        | Runs AWS Test Relay acceptance tests                                       | `make testaccrelay`                                                           |
| `all`              | Executes compile check, unit tests, workflow tests, and agent script tests | Full local verification pipeline                                              |

## Automatic Code Formatters (`format.js`)

Automated code formatting applies style rules across multiple languages:

| Target          | Executable Command                             | Target Files                                   |
| :-------------- | :--------------------------------------------- | :--------------------------------------------- |
| `go` / `gofmt`  | `gofmt -s -w -e .`                             | All `.go` source files                         |
| `prettier`      | `npx prettier --write .`                       | `.js`, `.mjs`, `.json`, `.md`, `.yml`, `.yaml` |
| `shfmt`         | `shfmt -i 2 -ci -bn -w <files>`                | All shell scripts (`*.sh`)                     |
| `golangci-lint` | `golangci-lint run --timeout=5m --fix`         | Go source files (root and `test/`)             |
| `all`           | All above formatters in deterministic sequence | Entire repository                              |

Dry-run verification is supported using the `--check` flag on `format.js`.

## Common Validation Failures & Remediation

1. **Spell Check (`cspell`)**: If valid domain terms, acronyms, or proper names fail spell check, add them to `.cspell/project-words.txt` in lowercase, keeping it sorted. For a deliberate misspelling (for example in a test), add a `cspell:ignore <word>` comment to that file instead.
2. **Markdown Lint (`markdownlint`)**: Ensure clean line breaks, code fence language tags (e.g. ` ```bash `), and single top-level headings.
3. **Go Linter (`golangci-lint`)**: Address unchecked errors, unused variables, and formatting. Auto-fixable issues can be resolved with `node .gemini/skills/code-validation/scripts/format.js golangci-lint`.
4. **Shell Script Formatting (`shfmt`)**: Indentation issues can be resolved with `node .gemini/skills/code-validation/scripts/format.js shfmt`.
