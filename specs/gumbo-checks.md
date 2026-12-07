---
id: SPEC-gumbo-checks
title: Checks command, to see and run a project's checks the way the dispatcher does
status: ruled
owner: Noladev
date: 2026-12-07
decisions: []
---

# Checks command, to see and run a project's checks the way the dispatcher does

## Intent

The dispatcher locks a project's checks by hash and runs them itself (SPEC-gumbo-dispatch). A
person has no way to see that list as Gumbo reads it, or to run it the same way before a dispatch
or while reviewing one. `gumbo checks` prints the commands and their lock hash, and `gumbo checks
--run` runs them in the repository with the dispatcher's own parsing, shell and environment, so a
local result means what a dispatch's result means.

## Not in scope

- Editing `.gumbo/checks`, or suggesting what it should hold.
- Running checks in a worktree or at another commit; the command uses the working tree as it is.
- Run records or evidence files; this is a person's tool, not a dispatch.

## Requirements

- **REQ-CHK-001**: When run inside a git repository, `gumbo checks` shall print each command `.gumbo/checks` lists in the repository's working tree, in order, parsed as the dispatcher parses it.
- **REQ-CHK-002**: The `gumbo checks` command shall print the file's lock hash, computed as the dispatcher computes it.
- **REQ-CHK-003**: If `.gumbo/checks` is missing or lists no command, then `gumbo checks` shall say so and exit with status 2.
- **REQ-CHK-004**: When given `--run`, `gumbo checks` shall run every command in the repository's top level with the dispatcher's shell and environment, and print each one's exit status and duration.
- **REQ-CHK-005**: When given `--run`, `gumbo checks` shall print the output of each command that fails.
- **REQ-CHK-006**: When given `--run`, `gumbo checks` shall exit with status 0 if every command passes, and 1 otherwise.

## Scenarios

### SCN-001: Listing the checks

Covers: REQ-CHK-001, REQ-CHK-002

Given a repository whose `.gumbo/checks` holds a comment, a blank line and two commands
When `gumbo checks` runs
Then it prints the two commands in order and the same hash the dispatcher records, and exits 0

### SCN-002: Running the checks

Covers: REQ-CHK-004, REQ-CHK-005, REQ-CHK-006

Given one command that passes and one that fails with a message
When `gumbo checks --run` runs
Then both commands' exit statuses are printed, the failing one's message is printed, and the exit status is 1; with only the passing command, the exit status is 0

### SCN-003: No checks

Covers: REQ-CHK-003

Given a repository with no `.gumbo/checks`, or one holding only comments
When `gumbo checks` runs
Then it says there are no checks and exits with status 2

## Ruling

Ruled 2026-12-07 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves. Antigravity approved the first draft with notes only. It is
the first spec built by `gumbo dispatch --pr`.
