---
id: SPEC-gumbo-history
title: A factory runs page from what is already public
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# A factory runs page from what is already public

## Intent

Readers believe a factory when they can check its record, failures included. Every pull request a
dispatch opens already carries its evidence in its description: the spec, the issue it closes, each
attempt and its review, and each CI push. `gumbo history` turns the repository's dispatch pull
requests into one Markdown page: a table of every run and its outcome, with totals, that anyone can
regenerate from the public repository. The owner ruled that the page shows public data only: no run
records, token counts or allowance.

## Not in scope

- Run records, token counts, wall time or allowance, by the owner's ruling.
- Commits a person added to a pull request after the dispatch.
- Pull requests from other repositories, and publishing the page automatically.
- A special message for a repository with no dispatch pull requests; the totals are zero and the table empty.

## Requirements

- **REQ-HIS-001**: The `gumbo history` command shall list every pull request in the current repository whose head branch starts with `gumbo/`, whether open, merged or closed, highest number first.
- **REQ-HIS-002**: The `gumbo history` command shall print a Markdown table with one row per pull request and the columns `Pull request`, `Spec`, `Issue`, `Attempts`, `CI pushes` and `Outcome`, and a cell with nothing to show holds `-`.
- **REQ-HIS-003**: The `gumbo history` command shall give in each row the pull request's number linked to its page, the spec from its description's `- Spec:` line, and the issue from its `- Closes #N` line.
- **REQ-HIS-004**: The `gumbo history` command shall give in each row's `Attempts` cell how many `## Attempt` headings the description has and how many of those headings end in `: approved`, as `approved of total`.
- **REQ-HIS-005**: The `gumbo history` command shall give in each row's `CI pushes` cell the outcome written after the colon of each `## CI after push N` heading, in order and separated by commas.
- **REQ-HIS-006**: The `gumbo history` command shall give in each row's `Outcome` cell `merged`, `closed` or `open`, from the pull request's state.
- **REQ-HIS-007**: If a pull request's description has no `# Dispatch` heading, then its row shall say `no evidence` in the `Attempts` cell, `-` in the `Spec`, `Issue` and `CI pushes` cells, and still give its outcome.
- **REQ-HIS-008**: The `gumbo history` command shall print, above the table, how many pull requests it lists, how many were merged, how many were closed without merging, and how many have a first `## Attempt` heading that ends in `: approved`.
- **REQ-HIS-009**: Where `--out FILE` is given, the `gumbo history` command shall write the page to FILE and print only the file's path.
- **REQ-HIS-010**: The `gumbo history` command shall read only pull request data from the forge, and shall not read run records.

## Scenarios

### SCN-001: A page from three runs

Covers: REQ-HIS-001, REQ-HIS-002, REQ-HIS-003, REQ-HIS-004, REQ-HIS-005, REQ-HIS-006, REQ-HIS-008, REQ-HIS-010

Given a fake forge with three `gumbo/` pull requests: one merged after one approved attempt and one passing CI push, one closed after an approved attempt and a vetoed CI-round attempt, one open with one approved attempt and no CI push yet, and a fourth pull request from another branch
When `gumbo history` runs with no run records present
Then it lists the three, highest number first, with their specs, issues, attempts, CI pushes and outcomes, leaves out the fourth, and the totals say 3 listed, 1 merged, 1 closed, 3 approved on their first attempt

### SCN-002: A description without evidence

Covers: REQ-HIS-007

Given a `gumbo/` pull request whose description someone replaced
When `gumbo history` runs
Then its row says `no evidence` and gives its outcome

### SCN-003: Writing the page

Covers: REQ-HIS-009

Given `--out docs/RUNS.md`
When `gumbo history` runs
Then the page is in `docs/RUNS.md` and the command prints only that path

## Tasks

- [x] **TASK-1**: Add `gumbo history`, reading dispatch pull requests from the forge into a Markdown page. Covers: REQ-HIS-001, REQ-HIS-002, REQ-HIS-003, REQ-HIS-004, REQ-HIS-005, REQ-HIS-006, REQ-HIS-007, REQ-HIS-008, REQ-HIS-009, REQ-HIS-010

## Ruling

Public data only was ruled by the owner on 2026-12-14. The spec text was ruled by delegate the same
day, under the owner's standing instruction to rule factory specs that a cross-family lagniappe
review approves: Antigravity approved the draft and the clarified text with notes only.
