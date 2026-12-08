---
id: SPEC-gumbo-dispatch-tasks
title: Dispatch by task, building a spec one slice per author run
status: ruled
owner: Noladev
date: 2026-12-07
decisions: []
---

# Dispatch by task, building a spec one slice per author run

## Intent

SPEC-gumbo-dispatch builds a whole spec in one author run, which caps how big a spec can be. A
project that splits its specs into tasks (Roux does, with `roux tasks`) names a command in
`.gumbo/tasks` that prints a spec's tasks as JSON. The dispatcher then builds the open tasks one
at a time on one branch, each a full dispatch attempt with its own checks, review and retry, and
asks the command again after each one to confirm the task now reports done. Gumbo still never
parses the spec; the project's command does.

## Not in scope

- Running tasks in parallel, or in any order but the list's.
- Producing the task list; the project's command does.
- A pull request per task; `--pr` opens one after every task is done.

## Requirements

### Reading tasks

- **REQ-DTK-001**: Where `.gumbo/tasks` exists at the base, the dispatcher shall read its first command line, ignoring blank lines and lines starting with `#`.
- **REQ-DTK-002**: When a dispatch with a tasks command starts, the dispatcher shall run that command in the new worktree with the spec's path as its last argument and read a JSON list of tasks, each with a string `id`, a boolean `done` and a string `prompt`.
- **REQ-DTK-003**: If the tasks command fails or prints anything but such a list, then the dispatch command shall remove the new worktree and branch and exit with status 2.
- **REQ-DTK-004**: If the list is empty, then the dispatcher shall build the whole spec as SPEC-gumbo-dispatch describes.
- **REQ-DTK-005**: If the list isn't empty and every task is already done, then the dispatch command shall remove the new worktree and branch and exit with status 2.

### Building tasks

- **REQ-DTK-006**: The dispatcher shall build the tasks that aren't done in list order, each on top of the one before.
- **REQ-DTK-007**: The dispatcher shall give the author the spec as SPEC-gumbo-dispatch does, followed by the task's `prompt` unchanged.
- **REQ-DTK-008**: The dispatcher shall handle each task as SPEC-gumbo-dispatch handles the whole spec, with one retry per task.
- **REQ-DTK-009**: When a task's author run has been committed, the dispatcher shall run the tasks command again in the worktree, and if that fails or the task doesn't report done, then shall treat the attempt as failed.
- **REQ-DTK-010**: When the judge reviews a task, the dispatcher shall show it the spec, the task's `prompt`, and only the change since the previous task's last commit, or since the base for the first task.
- **REQ-DTK-011**: If a task isn't approved after its retry, then the dispatcher shall stop, building no later task.
- **REQ-DTK-012**: The dispatcher shall record the task's ID in each run record and in the evidence.
- **REQ-DTK-013**: When a dispatch with tasks ends, the dispatch command shall exit with status 0 only if every task it built was approved.

## Scenarios

### SCN-001: Two tasks, built in order

Covers: REQ-DTK-001, REQ-DTK-002, REQ-DTK-006, REQ-DTK-007, REQ-DTK-008, REQ-DTK-009, REQ-DTK-010, REQ-DTK-012, REQ-DTK-013

Given a `.gumbo/tasks` command that lists one done task and two open ones and reports a task done once its marker file exists, and an author that writes the marker
When dispatch runs
Then the author runs twice, once per open task, with that task's prompt after the spec; the second review sees only the second task's change; the records and evidence name both tasks; and the exit status is 0

### SCN-002: A task that never finishes

Covers: REQ-DTK-009, REQ-DTK-011, REQ-DTK-013

Given an author that never writes the first task's marker
When dispatch runs
Then the first task gets two attempts, both failed, the second task never runs, and the exit status is 1

### SCN-003: Nothing to build by task

Covers: REQ-DTK-003, REQ-DTK-004, REQ-DTK-005

Given a tasks command that prints `oops`, one that prints `[]`, and one whose tasks are all done
When dispatch runs with each
Then the first and third exit 2 with no worktree or branch left, and the second builds the whole spec in one run

## Ruling

Ruled 2026-12-07 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves. Antigravity approved the first draft with notes only.
