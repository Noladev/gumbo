---
id: SPEC-gumbo-exclude-file
title: A project's list of files the judge never sees
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# A project's list of files the judge never sees

## Intent

`--exclude` leaves files out of one judged diff, but a team that must never send its fixtures to a
judge (sample data, snapshots, material that is private) keeps that rule in one person's head and
retypes it on every run. Dispatch's reviews can't exclude anything. A committed `.gumbo/exclude`
file lists the globs once, and every judge run in the project honours it. Dispatch reads the list
from the commit it branched from, so an author can't hide its own change from the judge.

## Not in scope

- Glob syntax beyond what `--exclude` accepts.
- Keeping excluded files away from the author.
- A way to turn the list off for one run.

## Requirements

- **REQ-XFL-001**: The `.gumbo/exclude` file shall hold one glob per line, in the syntax `--exclude` accepts, where blank lines and lines starting with `#` are ignored.
- **REQ-XFL-002**: When `gumbo lagniappe` judges a diff in a repository with a `.gumbo/exclude` file in its working tree, it shall leave out the files that match the file's globs as well as those that match `--exclude`.
- **REQ-XFL-003**: When `gumbo dispatch` asks the judge to review an attempt, it shall leave out of the reviewed diff the files that match the globs in `.gumbo/exclude` as it stood at the dispatch's base commit.
- **REQ-XFL-004**: If a diff changes `.gumbo/exclude` itself, then the judge shall be given that change, whatever the globs say.
- **REQ-XFL-005**: The `.gitignore` that Gumbo writes in `.gumbo` shall leave `.gumbo/exclude` tracked.
- **REQ-XFL-006**: When a judge run leaves files out because of `.gumbo/exclude`, its run record shall list them with the files `--exclude` left out.

## Scenarios

### SCN-001: Fixtures never reach the judge

Covers: REQ-XFL-001, REQ-XFL-002, REQ-XFL-006

Given a `.gumbo/exclude` holding a comment, a blank line and `testdata/*.json`, and a diff changing `testdata/a.json` and `main.go`
When `gumbo lagniappe --base main` runs
Then the judge sees only `main.go`, and the run record lists `testdata/a.json` as left out

### SCN-002: An author can't widen the list

Covers: REQ-XFL-003, REQ-XFL-004

Given a base commit whose `.gumbo/exclude` holds `testdata/*`, and an attempt that adds `*.go` and `.gumbo/*` to the file and changes `main.go`
When dispatch asks the judge to review the attempt
Then the judge sees the change to `.gumbo/exclude` and to `main.go`

### SCN-003: The list is committed

Covers: REQ-XFL-005

Given a repository where dispatch wrote `.gumbo/.gitignore`
When a person adds `.gumbo/exclude`
Then `git status` shows it as a new file to commit

## Tasks

- [ ] **TASK-1**: Read `.gumbo/exclude` in `gumbo lagniappe` and in dispatch's reviews, and keep it tracked. Covers: REQ-XFL-001, REQ-XFL-002, REQ-XFL-003, REQ-XFL-004, REQ-XFL-005, REQ-XFL-006

## Ruling

Ruled 2026-12-14 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves; Antigravity approved this text.
