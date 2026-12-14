# Gumbo

**A production-grade software factory for small teams, built on the coding-agent subscriptions you
already pay for.**

Software factories route approved work through coding agents, independent checks and evidence-based
review, so agent-written changes arrive verified and auditable instead of piling up in a review
queue. Today they mostly exist at companies spending thousands of dollars a day on per-token APIs.
Gumbo asks a different question: what does a *right-sized* factory look like for a team of two to
ten, running on the subscriptions its people already have? Today that's Claude Code and Antigravity;
next the other major vendors, then open-weights and local models. See [docs/ENGINES.md](docs/ENGINES.md).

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

## What "production-grade" means here

Not volume. Controls:

- **Every run leaves a record**: what was asked, what ran, what it cost in quota, what the checks
  and the judge said.
- **Nothing starts from a stranger's text.** Agents only act on work a maintainer approved.
- **Passing means something**: deterministic checks, a cross-family judge, and holdout tests the
  agent can't read.
- **Risk tiers**: docs and tests can fast-track on clean evidence; auth, data, schema and CI changes
  need a human.
- **No secrets in the agent's environment.**

## What "on your subscriptions" means here

- **Deterministic first.** Every step that can be a script is one, because scripts cost no quota.
- **Quota-aware.** Gumbo knows how much of each window is left and backs off before it gets in
  the way of your own work.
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
