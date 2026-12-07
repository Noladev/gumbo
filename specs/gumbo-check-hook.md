---
id: SPEC-gumbo-check-hook
title: Check after edit, a hook that runs a project's checks when an agent edits matching files
status: ruled
owner: Noladev
date: 2026-12-07
decisions: []
---

# Check after edit, a hook that runs a project's checks when an agent edits matching files

## Intent

An agent that writes a spec should learn it broke `roux check` the moment it saves the file, not
at CI time. This spec adds a format-neutral guard, `check-after-edit`, that runs after a write or
edit tool succeeds: when the edited file is under one of the paths it's given, it runs the command
it's given and, if that command fails, shows its output to the agent in the host's own way. It
also teaches `gumbo pack` to generate after-tool hooks with arguments, so the Roux plugin can ship
the guard for `specs/` and `decisions/` running `roux check`, in projects that opt in with a
`roux.yaml`. Gumbo never parses the spec; it only
runs the project's command.

Host behavior was verified live (Claude Code 2.1.337, Antigravity CLI 1.5.25). Claude Code shows
`{"decision":"block","reason":...}` from an after-tool hook to the model. Antigravity reads hook
output strictly (an unknown field voids the answer) and shows the model an `overwriteResult` in
place of the tool's result, which its hook input carries as `result`.

## Not in scope

- Blocking or undoing the edit. The file is already written; the guard only reports.
- Checking only the edited file. The command decides what it checks.
- Before-tool checks, or tools other than write and edit.
- Installing `roux` or `gumbo`; both must be on the PATH for the hook to work.

## Requirements

### Guard

- **REQ-HKC-001**: When a write or edit tool finishes and the edited file is inside one of the guard's `--paths` directories (comma-separated, relative to the agent's working directory), the `check-after-edit` guard shall run the command given after `--` in the agent's working directory.
- **REQ-HKC-002**: When the edited file is outside every `--paths` directory, or the tool isn't a write or edit tool, the guard shall not run the command.
- **REQ-HKC-003**: If the command exits with a non-zero status, then the guard shall report its combined output to the agent, cut to 4000 bytes with a note when longer, or the exit status when it printed nothing.
- **REQ-HKC-010**: Where `--only-if FILE` is given and FILE doesn't exist in the agent's working directory, the guard shall not run the command, so a plugin installed for every project acts only in projects that opt in.
- **REQ-HKC-004**: When the command exits with status zero, the guard shall report nothing to the agent.
- **REQ-HKC-005**: If the command can't start or runs longer than its time limit (`--timeout`, 20 seconds unless given), then the guard shall report nothing to the agent and shall describe the failure on standard error.
- **REQ-HKC-006**: The guard shall exit with status zero in every case, so a broken check never fails the agent's tool call.

### Host answers

- **REQ-HKC-007**: When reporting to Claude Code, the guard shall print `{"decision":"block","reason":R}`, where R is the report.
- **REQ-HKC-008**: When reporting to Antigravity, the guard shall print `{"overwriteResult":T}`, where T is the tool's original result and a blank line (when there is a result), then the report.
- **REQ-HKC-009**: When it has nothing to report, the guard shall print nothing to Claude Code and `{}` to Antigravity.

### Packing

- **REQ-PCK-001**: The pack command shall accept guards on the PostToolUse event, matching only the host's write and edit tools for `check-after-edit`.
- **REQ-PCK-002**: Where a guard in `plugin.json` lists `args`, the pack command shall append them, in order, to the generated hook command for both hosts.
- **REQ-PCK-003**: If a guard argument contains anything other than letters, digits and `_ . / , = : -`, then the pack command shall refuse it, so the generated command means the same in every shell.

## Scenarios

### SCN-001: A broken spec is reported in Claude Code

Covers: REQ-HKC-001, REQ-HKC-003, REQ-HKC-007

Given the guard is set up for `specs` with a command that fails and prints "1 problem"
When Claude Code reports a Write to `specs/a.md`
Then the guard prints a block decision whose reason contains "1 problem"

### SCN-002: A broken spec is reported in Antigravity

Covers: REQ-HKC-008

Given the same guard, and an Antigravity `write_file` whose result is "Created file."
When the guard runs
Then it prints an `overwriteResult` that starts with "Created file." and contains "1 problem"

### SCN-003: Passing checks and other files stay quiet

Covers: REQ-HKC-002, REQ-HKC-004, REQ-HKC-009

Given the guard is set up for `specs`
When a file under `src/` is written, or a spec is written and the command passes
Then nothing is printed to Claude Code and `{}` to Antigravity, and the command didn't run for `src/`

### SCN-007: Only projects that opt in

Covers: REQ-HKC-010

Given the guard has `--only-if roux.yaml` and the project has a `specs/` folder but no `roux.yaml`
When a spec is written
Then the command doesn't run; once `roux.yaml` exists, it does

### SCN-004: A broken check fails open

Covers: REQ-HKC-005, REQ-HKC-006

Given the command doesn't exist, or sleeps past the time limit
When a spec is written
Then the guard prints no report, explains on standard error, and exits zero

### SCN-005: Long output is cut

Covers: REQ-HKC-003

Given the failing command prints 10,000 bytes
When a spec is written
Then the report is at most 4000 bytes of output plus a note that it was cut

### SCN-006: Packing an after-tool guard

Covers: REQ-PCK-001, REQ-PCK-002, REQ-PCK-003

Given `plugin.json` declares `check-after-edit` on PostToolUse with args `--paths specs,decisions --only-if roux.yaml -- roux check`
When `gumbo pack` runs
Then both hosts' hooks run `gumbo hook check-after-edit --host H --paths specs,decisions --only-if roux.yaml -- roux check` for write and edit tools only, and an argument containing `;` is refused

## Ruling

Ruled 2026-12-07 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves. Antigravity approved it with notes only.
Amended the same day with REQ-HKC-010, found while installing the plugin for every project, and
reviewed again.
