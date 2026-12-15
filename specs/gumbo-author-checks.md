---
id: SPEC-gumbo-author-checks
title: The author runs the checks only through gumbo checks
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# The author runs the checks only through gumbo checks

## Intent

During its turn the author may run the locked check lines themselves, such as `go test ./...`, in
its own environment. Tests the author wrote then run with the person's home folder and credentials,
around the separate check environment that SPEC-gumbo-check-env gives the checks Gumbo runs, and
around the convention in docs/CONVENTIONS.md that checks run only through Gumbo. Allowing the
author one command instead, `gumbo checks --run`, sends every run of the checks through the same
environment, and later the same sandbox wrapper (roadmap #50). It also gives Antigravity, which on
Windows allows only exact command lines, one stable line to allow. The command carries the run's
lock, so if the author edits the check list, which already voids the run, the edited list never runs.
The research behind this is in the report "Agents keeping repo conventions" (2026-12-14). Tracked as
issue #51, after SPEC-gumbo-check-env-git, whose README text this one continues.

## Not in scope

- The judge, which runs no commands.
- Sandboxing the checks (roadmap #50).
- Gumbo's own run of the checks after the author, which already uses the separate environment.

## Requirements

- **REQ-ACK-001**: Where `--locked <SHA>` is given with `--run`, `gumbo checks` shall compare SHA with the hash `dispatch.Hash` gives for `.gumbo/checks`, and if they differ, run no check, print both hashes and that the check list changed, and exit 2.
- **REQ-ACK-002**: When `gumbo dispatch` runs the author, it shall allow it exactly one command, `gumbo checks --run --locked <SHA>` with the run's lock, followed by ` --real-home` where the dispatch was given `--real-home`, and no check line.
- **REQ-ACK-003**: The author's prompt shall name that command as the only command the author may run, and list the check lines it runs, for information.
- **REQ-ACK-004**: If no `gumbo` executable is found on `PATH`, then `gumbo dispatch` shall stop before the author runs, exit 2, and say that the author runs the checks through `gumbo` on `PATH`.
- **REQ-ACK-005**: The README's bullet on what the author may run, and the matching bullet in the README text of SPEC-gumbo-readme-micro, shall read: "**The author can run only Gumbo's check runner.** Its tools are limited to editing files and running `gumbo checks --run`, which runs the locked checks the way Gumbo does and refuses if the check list changed."
- **REQ-ACK-006**: The README's bullet on the checks' home folder, and the matching bullet in the README text of SPEC-gumbo-readme-micro, shall end at "and the network is open.", and the paragraph after the bullets shall read: "Sandboxing is planned: see [docs/ROADMAP.md](docs/ROADMAP.md)."

## Scenarios

### SCN-001: The lock holds

Covers: REQ-ACK-001

Given a repository with `.gumbo/checks` and its hash
When `gumbo checks --run --locked` runs with that hash, and again after a line is added to the file
Then the first runs the checks, and the second runs none, prints both hashes and exits 2

### SCN-002: The author gets one command

Covers: REQ-ACK-002, REQ-ACK-003

Given a dispatch with two check lines, run once without `--real-home` and once with it
When it asks a fake author engine to build
Then the request allows only `gumbo checks --run --locked <SHA>`, with ` --real-home` added in the second run, and the prompt names that command as the only one and lists both check lines

### SCN-003: No gumbo on PATH

Covers: REQ-ACK-004

Given a `PATH` with no `gumbo` executable
When `gumbo dispatch` runs
Then the author never runs, the message says why, and the exit code is 2

### SCN-004: The README keeps up

Covers: REQ-ACK-005, REQ-ACK-006

Given the README and SPEC-gumbo-readme-micro
When a reader looks at what runs on their machine
Then both read as REQ-ACK-005 and REQ-ACK-006 give them, and the README test still passes

## Tasks

- [ ] **TASK-1**: Add `--locked` to `gumbo checks`, and allow the author only that command. Covers: REQ-ACK-001, REQ-ACK-002, REQ-ACK-003, REQ-ACK-004
- [ ] **TASK-2**: Update the README and its spec text. Covers: REQ-ACK-005, REQ-ACK-006

## Ruling

Ruled by delegate on 2026-12-14, under the owner's standing instruction to rule factory specs that
a cross-family lagniappe review approves, after the owner asked for these specs. Antigravity
approved it; its notes are folded in where they sharpen a requirement.
