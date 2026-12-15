---
id: SPEC-gumbo-clean
title: A dispatch's branch lives until its pull request closes
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# A dispatch's branch lives until its pull request closes

## Intent

Every dispatch leaves a worktree under `.gumbo/worktrees`, a local branch and a pushed `gumbo/`
branch, and nothing removes them: after two weeks of building itself, Gumbo's repository had 17
stale branches. GitHub's "automatically delete head branches", which `gumbo setup` recommends,
removes a pushed branch when its pull request merges, but not when it is closed, and never the
local worktree. The owner made cleanup part of the process (2026-12-14): a dispatch's worktree and
branches live until its pull request is merged or closed. `gumbo clean` shows what that leaves to
remove and removes it with `--apply`, and `gumbo intake` cleans up before it takes an issue. A new
`docs/CONVENTIONS.md` writes down this and the factory's other conventions in one place.

## Not in scope

- Dispatches that never opened a pull request; they stay for a person to inspect.
- Branches Gumbo didn't make.
- Run records, which are kept.

## Requirements

- **REQ-CLN-001**: When `gumbo clean` runs without `--apply`, it shall list each dispatch whose pull request is merged or closed, with its worktree, its local branch and its pushed branch where they exist, leaving out dispatches with none of these left, and change nothing.
- **REQ-CLN-002**: Where `--apply` is given, `gumbo clean` shall remove each listed worktree, local branch and pushed branch, and print each one it removed.
- **REQ-CLN-003**: The `gumbo clean` command shall only remove a branch whose name starts with `gumbo/` and that a run record in the repository names as a dispatch's branch.
- **REQ-CLN-004**: The `gumbo clean` command shall leave alone a dispatch whose pull request is open, and a dispatch with no pull request, and shall list them as kept with the reason.
- **REQ-CLN-005**: If a dispatch's worktree has uncommitted changes or untracked files, then `gumbo clean`, with or without `--apply`, shall list it as kept with that reason and keep its branches.
- **REQ-CLN-006**: If removing one item fails, then `gumbo clean` shall name it and the reason, go on with the rest, and exit 1.
- **REQ-CLN-007**: When `gumbo intake` starts, it shall clean up as `gumbo clean --apply` does before it takes an issue, and print what it removed, and where an item can't be removed it shall say so and still take the issue.
- **REQ-CLN-008**: The `docs/CONVENTIONS.md` file shall list the factory's conventions: the `gumbo/` branch name, that a dispatch's branches live until its pull request is merged or closed, the `Spec:` line, the `approved` label and who may add it, the `gumbo:` labels, that Gumbo never merges, and that run records stay on the person's machine.

## Scenarios

### SCN-001: Merged and closed dispatches are cleaned up

Covers: REQ-CLN-001, REQ-CLN-002, REQ-CLN-003

Given a fake forge and repository with four dispatches whose pull requests are merged, closed, open, and missing, and a branch `feature/x` with no run record
When `gumbo clean` runs, and then `gumbo clean --apply`
Then the first lists the merged and closed dispatches and changes nothing, and the second removes their worktrees, local branches and pushed branches and leaves `feature/x`

### SCN-002: What stays

Covers: REQ-CLN-004, REQ-CLN-005, REQ-CLN-006

Given the open and missing dispatches above, a merged dispatch whose worktree has an uncommitted file, and a forge that refuses to delete one pushed branch
When `gumbo clean --apply` runs
Then the open, missing and uncommitted dispatches are listed as kept with their reasons, the refused branch is named with the forge's reason, the rest are removed, and it exits 1

### SCN-003: Intake tidies first

Covers: REQ-CLN-007

Given a merged dispatch and an approved issue
When `gumbo intake` runs
Then it removes the merged dispatch's worktree and branches, prints them, and then takes the issue

### SCN-004: The conventions in one place

Covers: REQ-CLN-008

Given `docs/CONVENTIONS.md`
When a reader looks for how Gumbo names branches, approves work and labels issues
Then each convention listed in REQ-CLN-008 is there

## Tasks

- [x] **TASK-1**: Add `gumbo clean`, and clean up at the start of `gumbo intake`. Covers: REQ-CLN-001, REQ-CLN-002, REQ-CLN-003, REQ-CLN-004, REQ-CLN-005, REQ-CLN-006, REQ-CLN-007
- [x] **TASK-2**: Write `docs/CONVENTIONS.md`. Covers: REQ-CLN-008

## Ruling

The owner made cleanup part of the process on 2026-12-14. Ruled by delegate the same day, under
the owner's standing instruction to rule factory specs that a cross-family lagniappe review
approves; Antigravity approved it, and its notes are folded in.
