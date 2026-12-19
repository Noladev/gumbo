---
id: SPEC-gumbo-ledger-dispatch
title: The ledger counts dispatches, and Claude Code's allowance from headless runs
status: ruled
owner: Noladev
date: 2026-12-08
decisions: []
---

# The ledger counts dispatches, and Claude Code's allowance from headless runs

## Intent

The ledger is how Gumbo answers "what did this change cost?", and today it misses most of the
answer. A dispatch keeps its run records in a folder of its own under the runs directory, and
the ledger reads only the top level, so it reports no runs after a whole dispatch. And Claude
Code reports its allowance only to its status line, which headless runs never draw, so a Claude
Code run's budget is whatever an interactive session last saw, or unknown.

Headless Claude Code does report its allowance windows while it runs, as a `rate_limit_event` in
its `stream-json` output (seen in Claude Code 2.1.337, undocumented). Gumbo shall read that, and
the ledger shall read dispatch folders, so a dispatch's cost shows up on both engines.

## Not in scope

- Telling apart allowance a run used from what the person used in Claude Code at the same time;
  they share one allowance.
- More precision than Claude Code reports.
- Totals per issue, per pull request or per dispatch folder.

## Requirements

- **REQ-LDP-001**: The `gumbo ledger` command shall read run records in the runs directory's direct subfolders as well as in the runs directory itself.
- **REQ-LDP-002**: When Gumbo runs Claude Code headless and Claude Code reports allowance windows during the run, Gumbo shall save each window's used percentage and reset time, with the time it saw them, to Claude Code's budget snapshot before the run returns, as the status line does.
- **REQ-LDP-003**: If a headless Claude Code run reports no allowance windows, or reports them in a shape Gumbo doesn't recognise, then Gumbo shall leave the budget snapshot unchanged and still return the run's result.
- **REQ-LDP-004**: When Gumbo runs Claude Code headless, Gumbo shall still read the run's reply, structured output, model, turns and token counts.
- **REQ-LDP-005**: Where a run reports a window more than once, Gumbo shall save the last report of that window.
- **REQ-LDP-006**: When Gumbo saves allowance windows from a headless run, Gumbo shall keep the saved values of windows the run doesn't report.
- **REQ-LDP-007**: When Gumbo reads a `rate_limit_event`, it shall take the windows from `rate_limit_info.unifiedWindows`, reading the `five_hour` and `seven_day` entries as the 5h and weekly windows, each with a used percentage of 100 times its `utilization` and a reset time of its `resetsAt` in Unix seconds, and ignoring every other entry.

## Scenarios

### SCN-001: A dispatch shows up in the ledger

Covers: REQ-LDP-001

Given a runs directory holding one lagniappe record and a dispatch folder with two run records
When `gumbo ledger` runs
Then it counts three runs

### SCN-002: A headless run updates the allowance

Covers: REQ-LDP-002, REQ-LDP-004

Given a fake Claude Code that streams a reply and a `rate_limit_event` saying the weekly window is 30% used
When Gumbo runs it
Then the run's reply and token counts are read, and `gumbo budget` reports Claude Code's weekly window as 70% left

### SCN-003: No allowance reported

Covers: REQ-LDP-003

Given a saved snapshot, and a fake Claude Code that streams a reply with no `rate_limit_event`
When Gumbo runs it
Then the run's result is returned and the snapshot is unchanged

### SCN-004: Two reports in one run

Covers: REQ-LDP-005, REQ-LDP-006

Given a saved snapshot with a five-hour and a weekly window, and a fake Claude Code that reports the weekly window twice, first 30% then 31% used
When Gumbo runs it
Then the snapshot's weekly window is 31% used and its five-hour window is unchanged

### SCN-005: The event as Claude Code sends it

Covers: REQ-LDP-007

Given no saved snapshot, and a fake Claude Code that streams this event (the shape Claude Code 2.1.337 sent; numbers made up):

```json
{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1738857600,"rateLimitType":"seven_day","unifiedWindows":{"seven_day":{"utilization":0.3,"resetsAt":1738857600,"status":"allowed"},"seven_day_overage_included":{"utilization":0.5,"resetsAt":1738857600,"status":"allowed"}}}}
```

When Gumbo runs it
Then the snapshot's weekly window is 30% used and resets at 1738857600, and no other window is saved

## Tasks

- [x] **TASK-1**: Read run records in the runs directory's direct subfolders. Covers: REQ-LDP-001
- [x] **TASK-2**: Run Claude Code with streamed output, read its result from the stream, and save the allowance windows it reports. Covers: REQ-LDP-002, REQ-LDP-003, REQ-LDP-004, REQ-LDP-005, REQ-LDP-006
- [x] **TASK-3**: Read allowance windows from `rate_limit_info.unifiedWindows`, the shape Claude Code sends. Covers: REQ-LDP-007

## Ruling

Ruled 2026-12-08 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves. Antigravity approved the first draft with notes, vetoed the
clarified draft for bundling two rules in one requirement, and approved it once they were split.

Amended 2026-12-14: REQ-LDP-007, SCN-005 and TASK-3 added. The first build read the allowance from
`rate_limit_info.utilization`, a shape guessed because this spec gave no sample; Claude Code sends
the windows under `unifiedWindows`, so a live run recorded nothing.
