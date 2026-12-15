---
id: SPEC-gumbo-dispatch-guards
title: A dispatch passes Gumbo's guards itself, and they fail closed
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# A dispatch passes Gumbo's guards itself, and they fail closed

## Intent

Gumbo ships guards, such as `no-verify`, that run before an agent's tool calls. Live probes on
2026-12-14 (docs/ENGINES.md) found three gaps. `gumbo dispatch` passes neither engine its guards,
so they apply only where the person installed the Gumbo plugin. A guard that can't run lets the call
through: Claude Code does unless the hook sets `onFailure` to `block`, and Antigravity CLI always
does (since 1.5.25). And `gumbo hook` itself answers nothing when it can't read its input. The same
probes showed what works: Claude Code takes a hook in per-run settings, run without a shell from the
`gumbo` executable's full path, and with `onFailure: block` a hook that fails blocks the call.
Antigravity CLI loads no hooks from per-run settings, so for it dispatch requires the Gumbo plugin.
Engines older than the versions these were probed on are refused rather than trusted, and each
dispatch's evidence says which guards the author had and how, so a reviewer can see it. On
Antigravity a hook that can't start at all still lets the call through; failing closed there means
`gumbo hook` answering deny whenever it can't decide. The research
is in the report "Agents keeping repo conventions" (2026-12-14). Tracked as issue #73.

## Not in scope

- New guards; this passes the guards Gumbo already ships.
- The judge, which runs read-only and no commands.
- Recording each denial in the run record (issue #76).

## Requirements

- **REQ-GRD-001**: When `gumbo dispatch` runs Claude Code as the author, it shall pass in its per-run settings one `PreToolUse` hook for each before-tool guard Gumbo ships, matching the `Bash` and `PowerShell` tools, that runs the running `gumbo` executable by its full path with `command` and `args` and no shell, with `onFailure` set to `block`.
- **REQ-GRD-002**: When `gumbo dispatch` runs Antigravity CLI as the author, it shall first check with `agy plugin list` that the Gumbo plugin is enabled, and if it isn't, or the list can't be read, stop before the author runs, exit 2, and say that the Gumbo plugin must be installed and enabled in Antigravity.
- **REQ-GRD-003**: If `gumbo hook` can't read, parse or answer the input for a before-tool guard, then it shall block the call with a reason naming the error: for Claude Code by exiting 2 with the reason on stderr, and for Antigravity by printing a deny decision with the reason and exiting 0.
- **REQ-GRD-004**: If the author engine's version can't be read, or is older than the version its guards were probed on, Claude Code 2.1.337 or Antigravity CLI 1.5.31, then `gumbo dispatch` shall stop before the author runs, exit 2, and name the version it found, if any, and the version it needs.
- **REQ-GRD-005**: The evidence of each dispatch shall name the guards active for the author and whether they came in per-run settings or from the plugin.
- **REQ-GRD-006**: The bullet in docs/ENGINES.md that begins "**Gumbo's guards reach a dispatch only through a plugin the person installed.**" shall read: "**A dispatch passes Gumbo's guards itself.** Claude Code gets them in per-run settings with `onFailure: block`; Antigravity CLI loads no hooks from per-run settings, so a dispatch with it as the author requires the Gumbo plugin."

## Scenarios

### SCN-001: Claude Code gets the guards, failing closed

Covers: REQ-GRD-001, REQ-GRD-005

Given a dispatch with Claude Code as the author
When it builds the author's command line
Then the per-run settings hold a `PreToolUse` hook for `no-verify` matching `Bash` and `PowerShell`, running the `gumbo` executable's full path with arguments and `onFailure` `block`, and the evidence names the guard as active, from per-run settings

### SCN-002: Antigravity needs the plugin

Covers: REQ-GRD-002

Given a fake `agy` whose plugin list shows the Gumbo plugin disabled
When a dispatch with Antigravity CLI as the author starts
Then the author never runs, the message says the plugin must be installed and enabled, and the exit code is 2

### SCN-003: A guard that can't decide blocks

Covers: REQ-GRD-003

Given input that isn't valid JSON
When `gumbo hook no-verify` runs for Claude Code, and again for Antigravity
Then the first exits 2 with the error on stderr, and the second prints a deny decision naming the error and exits 0

### SCN-004: Old engines are refused

Covers: REQ-GRD-004

Given a fake Claude Code reporting version 2.1.300
When a dispatch starts with it as the author
Then the author never runs, the message names 2.1.300 and 2.1.337, and the exit code is 2

### SCN-005: The docs keep up

Covers: REQ-GRD-006

Given docs/ENGINES.md
When a reader looks at the re-probed findings
Then the bullet reads as REQ-GRD-006 gives it

## Tasks

- [x] **TASK-1**: Make `gumbo hook` fail closed. Covers: REQ-GRD-003
- [x] **TASK-2**: Pass the guards to the author, check the plugin and the versions, and update the docs. Covers: REQ-GRD-001, REQ-GRD-002, REQ-GRD-004, REQ-GRD-005, REQ-GRD-006

## Ruling

Ruled by delegate on 2026-12-14, under the owner's standing instruction to rule factory specs that
a cross-family lagniappe review approves, after the owner asked for these specs. Antigravity
approved it after a first veto for a requirement its Intent didn't mention; its notes are folded in where they sharpen a requirement.
