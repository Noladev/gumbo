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

> **Status: incubating.** Gumbo builds itself: [factory runs](docs/RUNS.md) lists every pull request
> it opened, vetoes and failed CI included.
>
> Read next: [what runs on your machine](#what-runs-on-your-machine) ·
> [how Gumbo compares to a full software factory](docs/CAPABILITIES.md) · [roadmap](docs/ROADMAP.md)

## Why a micro-factory

- **On your subscriptions, never per token.** Gumbo runs the official CLIs unmodified (`claude -p`,
  `agy -p`) on your own logins and never asks for an API key. It won't start a run when an allowance
  window has less left than you set, and every run leaves a record.
- **A second model family reviews every change.** *Lagniappe* is Louisiana French for "a little
  something extra": welcome from a baker, unwelcome from a coding agent. When Claude Code builds a
  change, Antigravity judges the diff against the spec and vetoes anything the spec didn't ask for,
  and the other way round.
- **Checks the author can't rewrite.** The commands in `.gumbo/checks` are locked by hash when a run
  starts, and a run that changed them is rejected, so an agent can't redefine what passing means.
- **One Go binary, no dependencies.** macOS, Linux and Windows, on x86_64 and ARM.

## What works today

A micro-factory is measured by its controls, not its volume. Every `works` row names the `gumbo`
command or flag that provides it, and a test fails if `gumbo`'s usage stops listing it.

| Control | Status | Command |
|---|---|---|
| Agents only act on work a maintainer approved | works | `gumbo intake` |
| Each run on its own branch, in a git worktree that leaves your checkout alone | works | `gumbo dispatch` |
| Deterministic checks, locked so the author can't change what it is measured by | works | `gumbo checks` |
| A judge from a different model family from the author | works | `gumbo lagniappe` |
| A pull request carrying the evidence; CI failures sent back to the author at most twice; never merged by Gumbo | works | `--pr` |
| Every run leaves a record: what was asked, what ran, what the checks and the judge said | works | `gumbo ledger` |
| A public page of every dispatch pull request and its outcome | works | `gumbo history` |
| Quota awareness: don't start a run when an allowance window is nearly spent | works | `--min-remaining` |
| Checks run with a home folder of their own and no credential variables | works | `gumbo checks` |
| A protected default branch and safe repository settings, planned before they're applied | works | `gumbo setup` |
| Holdout tests the agent can't read | planned | - |
| Risk tiers: docs and tests fast-track on clean evidence; auth, data, schema and CI changes need a human | planned | - |
| Secrets kept out of the agent's environment | planned | - |

## What runs on your machine

The author and the checks run as your own operating-system account, and the checks run code the
author wrote. What narrows that risk today:

- **Only approved work starts a run.** `gumbo intake` takes only issues a maintainer approved.
- **The author can run only Gumbo's check runner.** Its tools are limited to editing files and
  running `gumbo checks --run`, which runs the locked checks the way Gumbo does and refuses if the
  check list changed.
- **AI API keys are removed** from the author's and the checks' environment.
- **The checks Gumbo runs get a home folder of their own** and no credential variables, and git in
  a check has its general credential helper switched off, so code the author wrote doesn't find
  your SSH keys, GitHub login or cloud credentials where tools look for them. This isn't a
  sandbox: a file named by its full path can still be read, a program can still ask your operating
  system's credential store directly, and the network is open.
- **The judge can't change files.** It reads the spec and the diff, and only answers.

Sandboxing is planned: see [docs/ROADMAP.md](docs/ROADMAP.md).

## Within the terms

Each person runs Gumbo on their own login, with the official CLIs unmodified. Gumbo never reads,
stores, proxies or pools anyone's credentials, and it never shares a subscription. Work starts
only from issues a person approved, each run is bounded in time and retries, and Gumbo never
merges. If a vendor's terms don't allow something, Gumbo doesn't do it.

How each vendor's terms apply, what Gumbo does to stay within them, and what it can't settle for
you: [docs/TERMS.md](docs/TERMS.md).

## Try it

You need Go 1.26, git, and the engines you use, each installed and logged in with your own account:
[Claude Code](https://claude.com/claude-code) (`claude`), Antigravity (`agy`), and for pull requests
the GitHub CLI (`gh`). Gumbo finds them on your PATH (or set `GUMBO_CLAUDE_BIN` / `GUMBO_AGY_BIN`)
and keeps its own state per user in `~/.gumbo` (or `GUMBO_HOME`).

```sh
go install github.com/Noladev/gumbo/cmd/gumbo@latest
gumbo engines        # which engines are installed and logged in
gumbo budget         # how much of each allowance window is left
```

In a repository of yours, list the checks a change must pass in `.gumbo/checks`, one per line:

```sh
go vet ./...
go test ./...
```

Then:

```sh
gumbo setup          # see the branch rules and settings Gumbo recommends; --apply to make them
gumbo lagniappe --engine antigravity --spec specs/my-feature.md --base main   # judge a change
gumbo dispatch --spec specs/my-feature.md --author claude-code --judge antigravity --pr
gumbo intake --author claude-code --judge antigravity   # the oldest issue a maintainer approved
```

Gumbo saves the allowance Claude Code reports during the runs it starts. To see it from your
interactive sessions too, set Claude Code's status line to `{"type": "command", "command": "gumbo statusline"}`.

## Commands

| Command | What it does |
|---|---|
| `gumbo engines` | Which engines are installed and logged in |
| `gumbo budget` | How much of each allowance window is left, per engine |
| `gumbo setup` | Plan, then with `--apply` make, a protected default branch and safe repository settings |
| `gumbo checks` | List the locked checks and their hash; `--run` runs them as a dispatch does |
| `gumbo lagniappe` | Judge a spec, or a change against it, with a different model family; exit 0 approve, 1 veto, 2 not started, 3 no verdict |
| `gumbo dispatch` | Build a spec on its own branch: author, checks, review, one retry; `--pr` opens a pull request and watches CI |
| `gumbo intake` | Dispatch the oldest approved issue that names a spec, and report back on it |
| `gumbo clean` | List, then with `--apply` remove, the worktrees and branches of dispatches whose pull request is merged or closed |
| `gumbo ledger` | What runs cost, per engine and per spec |
| `gumbo history` | A Markdown page of every dispatch pull request and its outcome; `--json` the dispatch feed of those pull requests |
| `gumbo feed` | A JSON feed of what each local dispatch did, step by step, for views such as the kitchen |
| `gumbo statusline` | A Claude Code status line that records its allowance |
| `gumbo hook` | Guardrails for Claude Code and Antigravity hooks, such as blocking `git --no-verify` |
| `gumbo pack` | Generate Gumbo's plugin for every host (for working on Gumbo itself) |
| `gumbo record validate` | Check run records against their schema |
| `gumbo version` | Print the version |

## Built from parts you can use alone

Gumbo is a recipe, not a platform: each part is useful on its own, and they talk through files with
published schemas, never a shared server.

- [**Roux**](https://github.com/Noladev/firstroux): stack decisions and executable specs. One way to
  write what Gumbo builds; Gumbo takes any spec file.
- **lagniappe**: spec and diff in, approve or veto out, from a different model family.
- **quota ledger**: how much of each plan you're using, and on what.
- **dispatcher**: approved issue to a pull request with evidence.
- **harness kit**: hooks and skills that work the same in Claude Code and Antigravity.

## License

Apache 2.0: see [LICENSE](LICENSE).
