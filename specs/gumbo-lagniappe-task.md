---
id: SPEC-gumbo-lagniappe-task
title: Judge one task or milestone of a spec
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# Judge one task or milestone of a spec

## Intent

Teams write specs that hold several milestones and build them as a stack of pull requests, one
milestone each. Judged against the whole spec, a pull request for the second milestone gets
findings that belong to the fourth, and a person has to drop them by hand. A dispatch already tells
the judge which task an attempt builds. `gumbo lagniappe --task NAME` gives a person the same: the
judge is told which part of the spec the diff builds, by task ID or by a heading, so specs that
don't use Roux's task list work too.

## Not in scope

- Judging several tasks at once.
- Finding the task from a branch name or a pull request.
- Changing how dispatch picks its tasks.

## Requirements

- **REQ-LGT-001**: Where `--task NAME` is given and the spec's `## Tasks` section has a task whose ID is NAME, `gumbo lagniappe` shall give the judge that task's line as the task the diff builds.
- **REQ-LGT-002**: Where `--task NAME` is given and no task's ID is NAME, `gumbo lagniappe` shall give the judge, as the task the diff builds, the first heading whose text is NAME or starts with NAME followed by a colon or a space, with the text under it up to the next heading of the same or a higher level.
- **REQ-LGT-003**: If `--task NAME` matches neither a task nor a heading, then `gumbo lagniappe` shall not start the judge, shall say that NAME wasn't found, and shall exit with status 2.
- **REQ-LGT-004**: When `gumbo lagniappe` judges with `--task`, the run record shall hold the task text the judge was given.
- **REQ-LGT-005**: Where `--task` is given without `--diff` or `--base`, `gumbo lagniappe` shall refuse with a usage error, since a task narrows a judged change, not a spec review.

## Scenarios

### SCN-001: A task by ID

Covers: REQ-LGT-001, REQ-LGT-004

Given a spec whose tasks are TASK-1 and TASK-2, and a diff that builds TASK-1
When `gumbo lagniappe --base main --task TASK-1` runs
Then the judge's prompt holds TASK-1's line as the task, and the run record holds it too

### SCN-002: A milestone by heading

Covers: REQ-LGT-002

Given a spec with no tasks section and the headings `### Milestone 1: Import` and `### Milestone 2: Export`
When `gumbo lagniappe --base main --task "Milestone 2"` runs
Then the judge is given the Milestone 2 section and not the Milestone 1 section

### SCN-003: No such task

Covers: REQ-LGT-003, REQ-LGT-005

Given a spec without a task or heading named `Milestone 9`
When `gumbo lagniappe --base main --task "Milestone 9"` runs, and when `--task TASK-1` is given with no diff
Then the first exits 2 saying `Milestone 9` wasn't found, the second is a usage error, and no judge runs in either

## Tasks

- [ ] **TASK-1**: Add `--task` to `gumbo lagniappe`, finding the task by ID or heading. Covers: REQ-LGT-001, REQ-LGT-002, REQ-LGT-003, REQ-LGT-004, REQ-LGT-005

## Ruling

Ruled 2026-12-14 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves; Antigravity approved this text.
