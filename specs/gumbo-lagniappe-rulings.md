---
id: SPEC-gumbo-lagniappe-rulings
title: Give the judge rulings made after the spec
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# Give the judge rulings made after the spec

## Intent

Owners rule on questions after a spec is written: in a decisions register, in notes, in a pull
request's description. The judge sees only the spec, so it vetoes a change the owner approved the
day before as out of scope, and a person argues the veto by hand or edits the spec first (issue #5).
`gumbo lagniappe --rulings FILE` gives the judge those rulings beside the spec, and tells it that a
ruling wins where it and the spec disagree.

## Not in scope

- Finding rulings by itself, in pull request descriptions or registers.
- Amendment sections inside the spec file, and asking the judge to cite spec sections.
- Rulings for dispatch's reviews.

## Requirements

- **REQ-RUL-001**: Where `--rulings FILE` is given, `gumbo lagniappe` shall give the judge FILE's text, marked as rulings made after the spec.
- **REQ-RUL-002**: Where `--rulings FILE` is given, the judge's prompt shall say that where a ruling and the spec disagree, the ruling wins, and that a change a ruling allows is not scope creep.
- **REQ-RUL-003**: The `--rulings` flag shall be repeatable, and the judge shall be given each file in the order given.
- **REQ-RUL-004**: If a rulings file can't be read, then `gumbo lagniappe` shall not start the judge, shall name the file, and shall exit with status 2.
- **REQ-RUL-005**: When `gumbo lagniappe` judges with rulings, the run record shall hold each rulings file's path and SHA-256 hash.
- **REQ-RUL-006**: Where `--rulings` is given more than once, the judge's prompt shall say that where two rulings files disagree, the later one wins.

## Scenarios

### SCN-001: A ruling allows an extra change

Covers: REQ-RUL-001, REQ-RUL-002, REQ-RUL-005

Given a spec, a rulings file saying the owner approved an export button the spec doesn't mention, and a diff adding that button
When `gumbo lagniappe --base main --rulings rulings.md` runs
Then the judge's prompt holds the rulings after the spec with the rule that a ruling wins, and the run record names `rulings.md` with its hash

### SCN-002: Two files, one missing

Covers: REQ-RUL-003, REQ-RUL-004, REQ-RUL-006

Given `--rulings a.md --rulings b.md` where both exist, and then `--rulings missing.md`
When `gumbo lagniappe` runs each way
Then the first prompt holds a.md before b.md and says the later file wins, and the second run exits 2 naming `missing.md` without starting the judge

## Tasks

- [ ] **TASK-1**: Add repeatable `--rulings` to `gumbo lagniappe`, with the precedence rule in the prompt and the files in the run record. Covers: REQ-RUL-001, REQ-RUL-002, REQ-RUL-003, REQ-RUL-004, REQ-RUL-005, REQ-RUL-006

## Ruling

Ruled 2026-12-14 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves; Antigravity approved this text.
