---
id: SPEC-gumbo-docs-claims
title: The README claims only what runs
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# The README claims only what runs

## Intent

The README calls Gumbo "production-grade" and defines that by controls of which several aren't
built: holdout tests, risk tiers, secrets kept out of the agent's environment, and backing off
before a run gets in the way of the person's own work. Readers check the repository before they
believe a headline, and a gap between claim and code is what sank other agent-tool launches. The
README shall say what works today and what is planned, and a test shall keep each "works" claim
tied to a command that exists. `docs/CAPABILITIES.md` lists five factory metrics as if they were a
standard; they are metrics Gumbo chose, and it shall say so, and say which of them the ledger
reports today.

## Not in scope

- Rewriting other documents, or the README beyond the claims named here.
- The public factory runs page, contribution guides and a terms page.
- Building any of the planned controls.

## Requirements

- **REQ-DOC-001**: The README shall have a section titled `What works today` holding a table with the columns `Control`, `Status` and `Command`, where each status is `works` or `planned`, and a `planned` row's `Command` cell holds `-`.
- **REQ-DOC-002**: Where a row's status is `works`, its `Command` cell shall name the `gumbo` command or flag that provides the control, in backticks.
- **REQ-DOC-003**: The repository's tests shall fail if a `works` row names a command or flag that the output of `gumbo` run with no arguments doesn't contain.
- **REQ-DOC-004**: The table shall list holdout tests, risk tiers, and keeping secrets out of the agent's environment, each as `planned`.
- **REQ-DOC-005**: The table shall list quota awareness as `works`, provided by `--min-remaining`.
- **REQ-DOC-006**: The README shall describe quota awareness as a guard that won't start a run when a reported allowance window has less than the given percentage left.
- **REQ-DOC-007**: The README shall not contain the phrase `production-grade`, in any letter case.
- **REQ-DOC-008**: The README shall not contain the phrase `backs off`, in any letter case.
- **REQ-DOC-009**: The `docs/CAPABILITIES.md` file shall describe its factory metrics as metrics Gumbo chose, not an industry standard.
- **REQ-DOC-010**: The `docs/CAPABILITIES.md` file shall say which of its factory metrics `gumbo ledger` reports today.

## Scenarios

### SCN-001: Claims match commands

Covers: REQ-DOC-001, REQ-DOC-002, REQ-DOC-003

Given the README's `What works today` table
When the tests run
Then every `works` row names a command or flag that `gumbo`'s usage lists, and a row naming `gumbo nosuchcommand` as `works` would fail them

### SCN-002: Planned controls are marked planned

Covers: REQ-DOC-004, REQ-DOC-005, REQ-DOC-006, REQ-DOC-007, REQ-DOC-008

Given the README
When a reader looks for holdout tests, risk tiers, secret handling and quota awareness
Then the first three are marked `planned`, quota awareness is the `--min-remaining` guard marked `works`, and neither `production-grade` nor `backs off` appears

### SCN-003: Chosen metrics

Covers: REQ-DOC-009, REQ-DOC-010

Given `docs/CAPABILITIES.md`
When a reader reaches the factory metrics
Then it says Gumbo chose them and which ones `gumbo ledger` reports today

## Tasks

- [x] **TASK-1**: Add the `What works today` table and the test that checks it, and correct the README's claims. Covers: REQ-DOC-001, REQ-DOC-002, REQ-DOC-003, REQ-DOC-004, REQ-DOC-005, REQ-DOC-006, REQ-DOC-007, REQ-DOC-008
- [ ] **TASK-2**: Describe the factory metrics in `docs/CAPABILITIES.md` as Gumbo's choice, with what the ledger reports today. Covers: REQ-DOC-009, REQ-DOC-010

## Ruling

Ruled 2026-12-14 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves, and the owner's request to build the launch gates through
Gumbo. Antigravity vetoed two drafts for bundled requirements and approved the third with notes.

Amended 2026-12-14: the first build was vetoed for testing the wording requirements, which an
out-of-scope line excluded. Every requirement needs a test under the trace rule, so the line
contradicted it and is removed: tests for every requirement are in scope.
