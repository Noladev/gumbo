---
id: SPEC-gumbo-lagniappe-context
title: Give the judge the changed files, so it never needs a command
status: ruled
owner: Noladev
date: 2026-12-09
decisions: []
---

# Give the judge the changed files, so it never needs a command

## Intent

A judge reviewing a diff sometimes asks to run a command, presumably to read the code around the
change. It judges read-only, so the command is denied and no review happens: this stopped a
dispatch's CI round twice (issue #12). The owner ruled that the judge stays unable to run
commands and instead gets what it needs up front: with a diff, lagniappe puts the full text of
each changed file in the prompt, and tells the judge that commands aren't available.

## Not in scope

- Letting the judge run any command.
- Files the diff doesn't touch, and deleted files, which the diff already shows whole.
- Limiting the prompt's size. A change too large for the judge's context ends with no verdict.

## Requirements

- **REQ-JCX-001**: When lagniappe judges a diff, it shall put in the judge's prompt the full text of each file the diff adds or changes (for a renamed file, under its new path), as the file stands in the workspace being judged.
- **REQ-JCX-002**: Where the diff marks a file it adds or changes as binary, lagniappe shall name the file in the prompt instead of including its text.
- **REQ-JCX-003**: The lagniappe check shall neither include nor name in the prompt any file `--exclude` leaves out of the diff.
- **REQ-JCX-004**: When lagniappe judges a diff, the judge's prompt shall say that the judge can't run commands, and that the spec, the diff and the files given are what it has to judge with.

## Scenarios

### SCN-001: Changed files go with the diff

Covers: REQ-JCX-001, REQ-JCX-004

Given a workspace where `app/main.go` was changed and `app/new.go` added
When lagniappe judges the diff
Then the judge's prompt holds both files' full text, and says that commands aren't available and
that the spec, the diff and these files are what it has to judge with

### SCN-002: Binary and excluded files

Covers: REQ-JCX-002, REQ-JCX-003

Given a diff that changes `logo.png` and `testdata/big.json` as well as `app/main.go`, judged with `--exclude testdata/`
When lagniappe builds the prompt
Then it names `logo.png` without its bytes, holds `app/main.go`'s text, and leaves out `testdata/big.json`

## Tasks

- [ ] **TASK-1**: Put the changed files' text in the judge's prompt with a diff, and say commands aren't available. Covers: REQ-JCX-001, REQ-JCX-002, REQ-JCX-003, REQ-JCX-004

## Ruling

The approach (option A: the judge gets the changed files, and stays unable to run commands) was
ruled by the owner on 2026-12-09. The spec text was ruled by delegate the same day, under the
owner's standing instruction to rule factory specs that a cross-family lagniappe review approves:
Antigravity approved it with notes, which were applied before ruling.
