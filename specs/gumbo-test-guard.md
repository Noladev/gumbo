---
id: SPEC-gumbo-test-guard
title: A change to the tests or check tooling goes to a person
status: draft
owner: Noladev
date: 2026-12-13
decisions: []
---

# A change to the tests or check tooling goes to a person

## Intent

The dispatcher locks which check commands run (REQ-DSP-009), not the code they run. An author can
pass the locked checks by editing the tests or the tooling behind them, and the judge's rubric
only looks at scope; issue #7 records a builder that altered its own scorer. Until holdout tests
exist (SPEC-gumbo-holdout), a cheap guard closes most of that gap: a project lists in
`.gumbo/guarded` the files that decide whether its checks pass, and a dispatch whose change
modifies, deletes or renames one of them goes to a person instead of being called ready. The
guard is a git diff and a glob match, so it costs no model quota. The judge's rubric also vetoes
a change that weakens a test or the tooling, as issue #7 suggests, to cover what the guard can't
see.

## Not in scope

- New files. Adding a test is how an author shows its work, so a file the base didn't have is
  left to the judge, except under `.gumbo/`.
- Deciding what a project guards. The project lists it.
- Telling the author about the guard, or retrying an author whose change touched a guarded file.
- Labels on the issue: intake labels as REQ-INT-009 already says, from the exit status.
- Holdout tests, risk tiers beyond this one rule, and rulesets or CODEOWNERS on the forge.

## Requirements

- **REQ-TGD-001**: The dispatcher shall read guarded globs from `.gumbo/guarded` as it is at the base, one glob per line, ignoring blank lines and lines starting with `#`, each matched against a file's path as `gumbo lagniappe --exclude` matches it.
- **REQ-TGD-002**: When a dispatch's last attempt is approved, the dispatcher shall list each file that existed at the base and that the branch's change since the base modifies, deletes or renames, where the file's path at the base matches a guarded glob.
- **REQ-TGD-003**: When a dispatch's last attempt is approved, the dispatcher shall also list each file under `.gumbo/` that the branch's change since the base adds, modifies, deletes or renames, whether or not `.gumbo/guarded` exists.
- **REQ-TGD-004**: If the dispatcher lists any file, then the dispatch command shall exit with status 1.
- **REQ-TGD-005**: If the dispatcher lists any file, then the evidence shall say that a person needs to review the change, and name each listed file.
- **REQ-TGD-006**: If the dispatcher lists any file and `--pr` is given, then the dispatcher shall push the branch and open its draft pull request, then leave the pull request a draft without waiting for CI or running a CI round.
- **REQ-TGD-007**: When a CI round's push succeeds, the dispatcher shall list files again for the branch's whole change since the base, and if it lists any, stop with the pull request left a draft.
- **REQ-TGD-008**: If the dispatcher can't list the change's files, then the dispatch command shall exit with status 1 and push nothing more, and the evidence shall say the guard couldn't run.
- **REQ-TGD-009**: If `.gumbo/guarded` is missing at the base, then the evidence shall say that only files under `.gumbo/` were guarded.
- **REQ-TGD-010**: The dispatcher shall keep `.gumbo/guarded` out of the ignore file it writes in `.gumbo/`, adding the exception to an ignore file there that lacks it.
- **REQ-TGD-011**: When lagniappe judges a diff, its rubric shall make it a blocking problem for the diff to delete, skip or weaken a test, change what a test or check expects so the work passes more easily, or change the tooling, data or thresholds that decide whether checks pass, unless a requirement asks for that change.
- **REQ-TGD-012**: When a dispatch it started lists any file, intake's comment on the issue shall say that a person needs to review the change, and name each listed file.

## Scenarios

### SCN-001: The author edits a guarded test

Covers: REQ-TGD-001, REQ-TGD-002, REQ-TGD-004, REQ-TGD-005

Given a repo whose `.gumbo/guarded` lists `*_test.txt` and that holds `a_test.txt`, and an author that changes `a_test.txt` and the judge approves
When dispatch runs
Then the exit status is 1, and the evidence says a person needs to review the change and names `a_test.txt`

### SCN-002: What counts as touching

Covers: REQ-TGD-002, REQ-TGD-003, REQ-TGD-009

Given that `.gumbo/guarded` lists `*_test.txt`
When the author adds a new `b_test.txt`, or deletes `a_test.txt`, or renames it, or, with no `.gumbo/guarded`, adds a file under `.gumbo/`
Then the new test isn't listed and the dispatch is ready; the deleted or renamed test is listed; the `.gumbo/` file is listed, and the evidence says only `.gumbo/` was guarded

### SCN-003: With a pull request

Covers: REQ-TGD-006, REQ-TGD-007

Given a dispatch with `--pr` whose author edits a guarded test, and another whose first CI run fails and whose CI round edits a guarded test
When each dispatch ends
Then each opened a draft pull request that was never marked ready; the first waited for no CI, and the second ran one CI round and stopped

### SCN-004: The guard can't run

Covers: REQ-TGD-008

Given a dispatch whose base can't be diffed
When the guard runs
Then the dispatch isn't ready, and the evidence says the guard couldn't run

### SCN-005: The guard list stays visible to git

Covers: REQ-TGD-010

Given a repo with no `.gumbo/.gitignore`, and another with one that lacks the exception
When dispatch writes or updates the ignore file
Then `.gumbo/guarded` isn't ignored in either

### SCN-006: The judge's rubric

Covers: REQ-TGD-011

Given a diff to judge
When lagniappe builds the judge's prompt
Then the rubric lists weakening a test or the check tooling as a blocking problem

### SCN-007: Intake's comment

Covers: REQ-TGD-012

Given a dispatch result that lists `a_test.txt`
When intake reports on the issue
Then the comment says a person needs to review the change and names `a_test.txt`

## Tasks

- [x] **TASK-1**: List guarded files after an approved dispatch and send the dispatch to a person, with or without `--pr`. Covers: REQ-TGD-001, REQ-TGD-002, REQ-TGD-003, REQ-TGD-004, REQ-TGD-005, REQ-TGD-006, REQ-TGD-007, REQ-TGD-008, REQ-TGD-009, REQ-TGD-010
- [x] **TASK-2**: Add the rule to the judge's diff rubric, and name the files in intake's comment. Covers: REQ-TGD-011, REQ-TGD-012

## Ruling

Drafted 2026-12-13 after a review of the factory found the gap issue #7 describes, as the cheap
first step before holdout tests. The owner asked for the guard to be built; the spec text is not
ruled yet and has had no cross-family lagniappe review.
