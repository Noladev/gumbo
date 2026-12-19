# Gumbo: agent instructions

Gumbo is a software factory for small teams that runs on coding-agent subscriptions. This repo
incubates its primitives. Read [README.md](README.md) for the idea, [docs/ENGINES.md](docs/ENGINES.md)
for the engine and platform rules, [docs/ROADMAP.md](docs/ROADMAP.md) for what's next.

## Commands

- Build: `go build ./...`
- Test: `go test ./...`
- Vet: `go vet ./...`
- Regenerate plugin files: `go run ./cmd/gumbo pack`
- Check generated files are current: `go run ./cmd/gumbo pack --check` (CI fails if not)
- Which engines are ready: `go run ./cmd/gumbo engines`
- Scope-judge a spec with the other family: `go run ./cmd/gumbo lagniappe --engine antigravity --spec <file>`
  (run records go to `.gumbo/runs/`, which is git-ignored: they hold usage numbers)
- Remaining allowance per engine: `go run ./cmd/gumbo budget`
- What runs cost, per engine and spec: `go run ./cmd/gumbo ledger --since 168h`
- A public page of every dispatch pull request and its outcome, from the forge only:
  `go run ./cmd/gumbo history --out docs/RUNS.md`
- Build a spec on a fresh branch (checks from `.gumbo/checks`, review by the other engine):
  `go run ./cmd/gumbo dispatch --spec <file> --author claude-code --judge antigravity`
  (task by task when `.gumbo/tasks` names a tasks command, such as `roux tasks`)
  (each check runs with an empty home folder of its own and no credential variables; `--real-home`
  on `dispatch`, `intake` or `checks` runs them with yours)
- Take the oldest approved issue (label `approved`, a `Spec: <path>` line) to a pull request:
  `go run ./cmd/gumbo intake --author claude-code --judge antigravity`
- A dispatch whose change modifies, deletes or renames a file `.gumbo/guarded` lists (tests and check
  tooling) goes to a person: it exits 1 and a pull request stays a draft.
- See the checks a dispatch locks, and their hash: `go run ./cmd/gumbo checks`; run them as a
  dispatch does: `go run ./cmd/gumbo checks --run`
- Plan the `gumbo` ruleset on the default branch: `go run ./cmd/gumbo setup`; make it: `go run ./cmd/gumbo setup --apply`
- Specs (Roux format) and their test trace: `go run github.com/Noladev/firstroux/cmd/roux@<commit in ci.yml> check --trace .`

## Layout

- `cmd/gumbo/`: the `gumbo` CLI.
- `internal/`: packages behind the CLI (`dispatch`, `engine`, `history`, `hook`, `intake`, `lagniappe`, `ledger`, `pack`, `record`, `setup`).
- `specs/`: Gumbo's own specs, in Roux's format. Tests name the requirements they cover.
- `plugin/`: **the one source** for the Gumbo plugin (manifest, skills, hook definitions).
- `plugins/gumbo/`: **generated** plugin for Claude Code and Antigravity. Never edit by hand; edit
  `plugin/` and run `pack`.
- `schemas/`: published JSON schemas (the contracts between primitives).
- `primitives/`: incubating primitives.

## Rules

- **Engine-neutral.** No primitive assumes Claude Code or Antigravity. Engine differences live in
  adapters (`internal/hook` for hook dialects, `internal/engine` for headless runs).
- **Spec-format-neutral.** Primitives take a spec as a file and never parse its structure, so a
  project can use Roux's format, its own, or none. Roux is one producer of specs, not a dependency.
- **Subscriptions only.** Every model call goes through `internal/engine`, which strips API keys and
  refuses non-subscription logins. Never call a model API directly.
- **Every platform.** Code must work on macOS, Linux and Windows. Use `filepath`, never hardcoded
  separators; no shell-specific syntax in generated hook commands.
- **Standard library first.** Add a dependency only when it removes real complexity, and say why in
  the commit.
- **Never trust an agent's success.** Validate every structured result; invalid means failed.
- **Public repo hygiene.** No collaborator names, private project details, local paths, emails or
  account usage numbers in code, docs, tests or commit messages.
- **Guardrails fail safe for permissions, open for crashes.** A guard with no objection must never
  grant permission (Antigravity: answer `{"decision":"ask"}`; `{}` denies and `"allow"` bypasses
  the user's permissions. Claude Code: print nothing).
