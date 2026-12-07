---
id: SPEC-gumbo-ledger
title: Quota ledger v0, what agent runs cost in subscription allowance
status: ruled
owner: Noladev
date: 2026-12-07
decisions: []
---

# Quota ledger v0, what agent runs cost in subscription allowance

## Intent

Gumbo runs on subscriptions, so what limits the work is each plan's allowance (5-hour and weekly
windows, per model pool) and wall time, not money. Today nobody can say what a week of agent work
cost or which spec it went to. This spec adds `gumbo budget` to read what's left, a guard that
refuses to start a run on a nearly empty window, budget snapshots in every run record, and
`gumbo ledger` to total runs by engine and by spec. Claude Code tells only its status line what's
left, so `gumbo statusline` saves what it sees. It answers "what did last week's spec work
cost us in quota, per engine?", and gives Roux's provisional size limit the per-spec data it needs.

## Not in scope

- A live reading of Claude Code's allowance. No command reports it; only the status line sees it,
  so Gumbo saves what the status line last saw (REQ-BUD-006 to REQ-BUD-009) and says when it was seen.
- Money. Subscriptions are flat-rate; the ledger counts allowance, time and tokens.
- Syncing run records to a database, charts, or JSON output.
- Changing what the run record schema allows. v0 fills in fields it already has.
- Guarding runs other than lagniappe; it is the only command that runs an engine today.

## Requirements

### Budget

- **REQ-BUD-001**: The `gumbo budget` command shall print, for each engine, every allowance pool and window the engine reports, with the percentage remaining and when it resets.
- **REQ-BUD-002**: Where an engine can't report its remaining allowance, Gumbo shall show its budget as unknown, not fail or guess.
- **REQ-BUD-003**: When lagniappe runs an engine, Gumbo shall store that engine's budget from just before and just after the run in the run record.
- **REQ-BUD-004**: If lagniappe is given `--min-remaining N` and any window the engine reports has less than N percent left, then Gumbo shall not start the run and shall exit with status 2, naming the window.
- **REQ-BUD-005**: Where the engine's budget is unknown, the `--min-remaining` guard shall let the run start and say that it couldn't check.
- **REQ-BUD-006**: When Claude Code runs `gumbo statusline` as its status line, the command shall print one line naming the model and each allowance window's used percentage, even when the input can't be read.
- **REQ-BUD-008**: Where the status line input holds `rate_limits`, `gumbo statusline` shall save each window's used percentage and reset time, with the time it saw them, to `claude-budget.json` in Gumbo's home folder (`GUMBO_HOME`, or `.gumbo` in the user's home).
- **REQ-BUD-007**: Where a saved Claude Code snapshot has windows that haven't reset yet, Gumbo shall report Claude Code's budget as 100 minus each such window's used percentage, and as unknown otherwise.
- **REQ-BUD-009**: Where a budget comes from a saved snapshot, `gumbo budget` shall show when the snapshot was taken.

### Ledger

- **REQ-LED-001**: The `gumbo ledger` command shall read every run record in the runs directory, `.gumbo/runs` unless `--runs` names another.
- **REQ-LED-002**: The ledger shall report, per engine, the number of runs, total wall time, total tokens, and the number of runs with each result status.
- **REQ-LED-003**: The ledger shall report the same totals, and the allowance used, per spec file, for runs whose record names one.
- **REQ-LED-004**: The ledger shall report, per engine, pool and window, the allowance percentage used, summing each run's before-minus-after only where both snapshots show the same reset time.
- **REQ-LED-005**: Where `--since <duration>` is given (a duration such as `168h`), the ledger shall count only runs that started within that duration before now.
- **REQ-LED-006**: If a file in the runs directory isn't a valid run record, then the ledger shall name it as skipped and still report the rest.

## Scenarios

### SCN-001: Reading what's left

Covers: REQ-BUD-001, REQ-BUD-002

Given Antigravity reports a 5-hour window with 40% left and Claude Code reports nothing
When `gumbo budget` runs
Then it prints Antigravity's pool, window, 40% and reset time, and Claude Code as unknown

### SCN-005: Claude Code's allowance from the status line

Covers: REQ-BUD-006, REQ-BUD-007, REQ-BUD-008, REQ-BUD-009

Given Claude Code passes its status line a five-hour window 23.5% used and a seven-day window whose reset time has passed
When `gumbo statusline` runs, then `gumbo budget`
Then the status line prints one line, and the budget shows Claude Code's five-hour window with 76.5% left, the time it was seen, and no seven-day window
And with input that has no `rate_limits`, nothing is saved

### SCN-002: The guard refuses a nearly empty window

Covers: REQ-BUD-004, REQ-BUD-005

Given an engine whose 5-hour window has 5% left
When lagniappe runs with `--min-remaining 10`
Then it exits with status 2 naming that window, and doesn't start the engine
And with an engine whose budget is unknown, the run starts and says the budget couldn't be checked

### SCN-003: Runs record their budget

Covers: REQ-BUD-003

Given an engine with 80% left before a run and 75% after
When lagniappe judges a spec with it
Then the run record holds both snapshots

### SCN-004: Totals by engine, spec and window

Covers: REQ-LED-001, REQ-LED-002, REQ-LED-003, REQ-LED-004, REQ-LED-005, REQ-LED-006

Given a runs directory with two runs on one spec, one run on another, one run from last month, a window reset between one run's snapshots, and a file that isn't a run record
When `gumbo ledger --since 168h` runs
Then it totals the recent runs per engine and per spec, sums allowance used only across snapshots with the same reset time, leaves out last month's run, and names the bad file as skipped

## Ruling

REQ-BUD-006 to REQ-BUD-009 (Claude Code's allowance from its status line) were added 2026-12-07
and ruled by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves. Antigravity vetoed the first draft for two bundled
requirements, then approved the split.
