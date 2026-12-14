# Gumbo

**A governed software micro-factory for solo builders and small teams (1–10), built on the
coding-agent subscriptions you already pay for.**

Software factories route approved work through coding agents, independent checks and evidence-based
review, so agent-written changes arrive verified and auditable instead of piling up in a review
queue. Today they mostly exist at companies spending thousands of dollars a day on per-token APIs.
Gumbo asks a different question: what does a right-sized micro-factory look like for one builder
or a team of up to ten, running on the subscriptions they already have? Today that's Claude Code and
Antigravity; next the other major vendors, then open-weights and local models. See
[docs/ENGINES.md](docs/ENGINES.md).

Gumbo is a light factory, not a dark one. People stay at the two gates that matter: approving the
work and merging the result. Between them, Gumbo automates a bounded build, locked checks and a
review by a different model family, within the plan allowances you already pay for.

> **Status: incubating.** This repo is where Gumbo's primitives grow until they're ready to stand on
> their own. We're building in public, factory runs and all.
>
> Read next: [what a factory must do](docs/CAPABILITIES.md) · [engines](docs/ENGINES.md) ·
> [roadmap](docs/ROADMAP.md)

## The idea

Gumbo isn't a platform. It's a recipe: a set of **primitives**, each useful on its own, that roll up
into a factory.

| Primitive | Useful alone because… | In Gumbo, it's… | Status |
|---|---|---|---|
| [**Roux**](https://github.com/Noladev/firstroux) (the firstroux project) | Stack decisions and executable specs for any project | One way to write the task input (Gumbo takes any spec file) | Own repo; `roux check`, `roux packet` and two skills work |
| **lagniappe** | Spec + diff → approve or veto, judged by a *different* model family | The scope gate: *no lagniappe* | v0 in `gumbo lagniappe` |
| **harness kit** | One set of agent rules and skills that works in Claude Code and Antigravity; hooks that block test-skipping and lint overrides | The repo setup every project gets | Started: `no-verify` guard; `check-after-edit` runs a project's checks after each edit |
| **quota ledger** | "How much of my plan am I using, and on what?" | Cost per merged change, in quota | v0: `gumbo budget`, `gumbo ledger`, `gumbo statusline` |
| **dispatcher** | Approved issue → isolated worktree → bounded agent run → checks → PR with evidence | The assembly line | v0: `gumbo intake` takes an approved issue; `gumbo dispatch` builds its spec task by task, opens a PR and caps CI rounds at 2 |
| **holdout runner** | Tests the agent never sees, run against the build | The defence against agents gaming visible tests | Later |

Lowercase names are working names. The CLI for Roux is `roux`.

## What works today

A factory is measured by its controls, not its volume. These are the controls Gumbo aims for, and
which of them run today. Every `works` row names the `gumbo` command or flag that provides it, and a
test fails if `gumbo`'s usage stops listing it.

| Control | Status | Command |
|---|---|---|
| Every run leaves a record: what was asked, what ran, its quota cost, what the checks and the judge said | works | `gumbo ledger` |
| Agents only act on work a maintainer approved | works | `gumbo intake` |
| Deterministic checks, locked so the author can't change what it is measured by | works | `gumbo checks` |
| A judge from a different model family from the author | works | `gumbo lagniappe` |
| Quota awareness: don't start a run when an allowance window is nearly spent | works | `--min-remaining` |
| Holdout tests the agent can't read | planned | - |
| Risk tiers: docs and tests fast-track on clean evidence; auth, data, schema and CI changes need a human | planned | - |
| Secrets kept out of the agent's environment | planned | - |

## What "on your subscriptions" means here

- **Deterministic first.** Every step that can be a script is one, because scripts cost no quota.
- **Quota-aware.** Gumbo reads how much of each allowance window is left. Given
  `--min-remaining PCT`, `gumbo lagniappe`, `gumbo dispatch` and `gumbo intake` are guarded: they
  won't start a run when a reported allowance window has less than that percentage left. A run
  already going is not paused.
- **Cross-family by design.** The judge runs on a different model family from the author, which
  is better review *and* spreads load across subscriptions.
- **Within the terms.** Each person runs on their own login. The official CLIs run unmodified.
  Work starts from human-approved issues. Subscriptions are never pooled or shared. If a vendor's
  terms don't allow something, Gumbo doesn't do it.

## How the primitives fit together

Each primitive is a CLI plus an [Agent Skills](https://agentskills.io/specification) skill. They talk
through **files with published JSON schemas** (verdict, run record), never a shared server, so
you can adopt one without the rest. A spec is just a file: Gumbo doesn't parse its format, so you
can write specs with Roux, your own template, or plain prose. See [primitives/README.md](primitives/README.md) for
how a primitive incubates here and when it graduates to its own repo.

## What runs on your machine

The author and the checks run as your own operating-system account. The checks run code the
author wrote, with that account's access to your files and the network. What narrows that risk
today:

- **Only approved work starts a run.** `gumbo intake` takes only issues a maintainer approved.
- **The author can't run commands other than the locked checks.** Its tools are limited to
  editing files and running the commands in `.gumbo/checks`.
- **AI API keys are removed** from the author's and the checks' environment.
- **The judge can't change files.** It reads the spec and the diff, and only answers.

Running the checks in a separate environment, and stronger isolation, are planned: see
[docs/ROADMAP.md](docs/ROADMAP.md).

## Try it

You need Go, git, and the engines you use, each installed and logged in with your own account:
[Claude Code](https://claude.com/claude-code) (`claude`), Antigravity (`agy`), and for pull requests
the GitHub CLI (`gh`). Gumbo finds them on your PATH (or set `GUMBO_CLAUDE_BIN` / `GUMBO_AGY_BIN`)
and keeps its own state per user in `~/.gumbo` (or `GUMBO_HOME`). It never asks for an API key.

```sh
go install github.com/Noladev/gumbo/cmd/gumbo@latest
gumbo engines        # which engines are installed and logged in
gumbo budget         # how much of each subscription window is left
```

Gumbo saves the allowance Claude Code reports during the headless runs it starts. To see it from
your interactive sessions too, set the status line in your Claude Code settings to
`{"type": "command", "command": "gumbo statusline"}`.

Then, in a repo of yours:

```sh
gumbo lagniappe --engine antigravity --spec specs/my-feature.md --base main   # judge a change
gumbo lagniappe --engine antigravity --spec specs/my-feature.md --base main \
  --exclude testdata/ --exclude '*.snap'   # the same, leaving fixtures and snapshots out of the diff
gumbo dispatch --spec specs/my-feature.md --author claude-code --judge antigravity --pr
gumbo intake --author claude-code --judge antigravity   # the oldest issue a maintainer labelled `approved`
```

A dispatch runs the commands listed in `.gumbo/checks` (one per line) and locks them, so the author
can't change what it is measured by. `gumbo` with no arguments lists every command.

## License

[Apache-2.0](LICENSE)
