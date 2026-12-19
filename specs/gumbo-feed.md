---
id: SPEC-gumbo-feed
title: A feed of what each dispatch did, for views such as the kitchen
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# A feed of what each dispatch did, for views such as the kitchen

## Intent

The owner set the direction on 2026-12-14: a kitchen view, drawn as a New Orleans restaurant where
every cook, judge and critic can be clicked, built as a sibling project that reads a schema Gumbo
publishes. Gumbo's part is the data, so the view only draws and never decides what is true.

Today a dispatch writes a run record once per attempt, when the attempt ends. Nothing marks when
the author, a check or the judge starts, or when a CI wait starts and ends. This spec adds a small
`events.jsonl` that `gumbo dispatch` appends to at each of those points, and one feed format, the
dispatch feed, made two ways: `gumbo feed` from the local run folders, and `gumbo history --json`
from public pull requests alone. Every actor in a feed names the record or CI job behind it, and the
format has no place for allowance, usage, paths or output, so any view of it is safe to show.

## Not in scope

- The kitchen itself, which lives in its own repository.
- Sub-agents and tool calls inside a run (opt-in local traces, roadmap #65).
- Streaming: a view reads the feed again to see new events.
- Changes to the run-record schema.
- Flags that filter or limit what `gumbo feed` lists.

## Requirements

- **REQ-FED-001**: When a dispatch starts, lists its tasks, starts the author, a check or the judge, gets a verdict, opens its pull request, starts or ends a CI wait, or ends, `gumbo dispatch` shall append one JSON line to `events.jsonl` in its run folder, with the time and the kind of event, and the attempt and task where it has them.
- **REQ-FED-002**: The `events.jsonl` file shall hold no allowance, budget, token or turn numbers, no local paths and no output of the checks or engines.
- **REQ-FED-003**: If appending an event fails, then `gumbo dispatch` shall print a note and carry on, with the outcome it would otherwise have had.
- **REQ-FED-004**: The `schemas/dispatch-event.v0.schema.json` file shall describe one event line, allow no property it doesn't name, and name none for allowance, budget, tokens, turns, local paths or output.
- **REQ-FED-005**: The `schemas/dispatch-feed.v0.schema.json` file shall describe a feed as a list of dispatches in the order they started (by pull request number in a feed built from pull requests), each with its id, spec, outcome, actors and ordered steps, and its issue and pull request where it has them, allow no property it doesn't name, and name none for allowance, budget, tokens, turns, local paths or output.
- **REQ-FED-006**: The feed shall list as a dispatch's actors the author and the judge of each attempt, with the kind `agent` and the id of the run record that holds them, and each CI job, with the kind `check` and the job's name; a locked check's step has its attempt's author as its actor.
- **REQ-FED-007**: The feed shall give each step its kind, and its time, actor, attempt and task where it has them, with a check's command, exit code and seconds, a verdict's decision and reasons, or each CI job's name and result.
- **REQ-FED-008**: When `gumbo feed` runs in a repository, it shall print a feed built from `.gumbo/runs/` alone, with each step's time, a dispatch still running given the outcome `running`, and no dispatches when there are none, without contacting the forge or changing any file.
- **REQ-FED-009**: Where a dispatch has no `events.jsonl`, or a line of it doesn't parse, `gumbo feed` shall build its steps from its run records and `evidence.md`, mark each time it works out from them as inferred, and give no time where it can't work one out.
- **REQ-FED-010**: Where `--json` is given, `gumbo history` shall print a feed built only from the dispatch pull requests it reads, with steps in the order of their evidence and no times, in place of the page.

## Scenarios

### SCN-001: A dispatch leaves its events behind

Covers: REQ-FED-001, REQ-FED-002, REQ-FED-004

Given a fake author and judge that approve the first of two tasks and veto the second twice
When `gumbo dispatch` runs
Then `events.jsonl` lists each event in order with its attempt and task, every line passes the event schema, and no line holds a usage number, a path or output

### SCN-002: Events never decide a dispatch

Covers: REQ-FED-003

Given a run folder where `events.jsonl` can't be written
When `gumbo dispatch` runs with an author and judge that approve
Then it prints a note about the events file and ends ready, as it would have otherwise

### SCN-003: The local feed

Covers: REQ-FED-005, REQ-FED-006, REQ-FED-007, REQ-FED-008

Given a repository with a dispatch that was vetoed once, then approved, then failed CI once and passed
When `gumbo feed` runs with no forge available
Then the feed passes the feed schema, its author and judge actors name their run records, its CI actors name their jobs, its steps carry times, checks, verdicts and CI results, and no file changed

### SCN-004: Older dispatches still appear

Covers: REQ-FED-009

Given a dispatch recorded before `events.jsonl` existed
When `gumbo feed` runs
Then its attempts, checks, verdicts and CI results appear, and every time worked out from its records is marked inferred

### SCN-005: The public feed

Covers: REQ-FED-010

Given a fake forge with a merged and a closed `gumbo/` pull request, and no run records
When `gumbo history --json` runs
Then it prints a feed that passes the feed schema, with each pull request's steps in the order of its evidence, no times, and actors that name the run records and CI jobs its evidence lists

## Tasks

- [x] **TASK-1**: Append `events.jsonl` from `gumbo dispatch`, and publish its schema. Covers: REQ-FED-001, REQ-FED-002, REQ-FED-003, REQ-FED-004
- [x] **TASK-2**: Publish the feed schema and add `gumbo feed`. Covers: REQ-FED-005, REQ-FED-006, REQ-FED-007, REQ-FED-008, REQ-FED-009
- [x] **TASK-3**: Add `--json` to `gumbo history`. Covers: REQ-FED-010

## Ruling

The owner set the direction on 2026-12-14: the kitchen is a sibling project, and Gumbo provides
the data. Ruled by delegate the same day, under the owner's standing instruction to rule factory
specs that a cross-family lagniappe review approves. Antigravity vetoed the first draft (a step
with several CI jobs had no valid actor), approved the revision, and its notes are folded in.
