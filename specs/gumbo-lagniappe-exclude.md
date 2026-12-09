---
id: SPEC-gumbo-lagniappe-exclude
title: Leave files out of the diff lagniappe judges
status: ruled
owner: Noladev
date: 2026-12-08
decisions: []
---

# Leave files out of the diff lagniappe judges

## Intent

Diffs that carry fixture and snapshot data (large JSON, `.snap` files, sample text) get very large,
and the judge spends its attention on data it can't meaningfully review. Today a caller has to
build the diff by hand with git pathspec excludes. `gumbo lagniappe --exclude GLOB` leaves
matching files out of the diff it judges, and the run record says which files were left out, so
a reader knows what wasn't judged (issue #4).

## Not in scope

- A project-wide list of excluded paths, and excluding files from a dispatch's reviews.
- Excluding parts of a file.
- Telling the judge which files were left out.
- Glob syntax beyond what REQ-EXC-003 describes, such as `**`.

## Requirements

- **REQ-EXC-001**: When `--exclude` is given, `gumbo lagniappe` shall leave out of the judged diff every file whose path matches one of the globs, whether the diff comes from `--base` or `--diff`.
- **REQ-EXC-002**: The `--exclude` flag shall be repeatable, each use adding one glob.
- **REQ-EXC-003**: The `--exclude` flag shall match each glob against a file's path relative to the repository, where `*` matches within one folder, a glob with no `/` matches a file name in any folder, and a glob ending in `/` matches every file at any depth under that folder, counted from the repository's top level.
- **REQ-EXC-004**: Where a file was renamed, lagniappe shall leave it out when either its old or its new path matches.
- **REQ-EXC-005**: The run record shall list the path of each file left out, using the new path for a renamed file.
- **REQ-EXC-006**: If every file in the diff is left out, then `gumbo lagniappe` shall not start the judge, say that nothing was left to judge, write a run record with the status `skipped`, and exit with status 2.

## Scenarios

### SCN-001: Fixtures left out

Covers: REQ-EXC-001, REQ-EXC-002, REQ-EXC-003, REQ-EXC-005

Given a diff changing `app/main.go`, `testdata/big.json` and `ui/__snapshots__/a.snap`
When lagniappe judges it with `--exclude testdata/ --exclude '*.snap'`
Then the judge's diff has only `app/main.go`, and the run record lists the other two

### SCN-002: A renamed fixture

Covers: REQ-EXC-004, REQ-EXC-005

Given a diff that changes `app/main.go` and renames `testdata/old.json` to `data/new.json`
When lagniappe judges it with `--exclude testdata/`
Then the judge's diff has only `app/main.go`, and the run record lists `data/new.json`

### SCN-003: Nothing left

Covers: REQ-EXC-006

Given a diff that changes only `testdata/big.json`
When lagniappe judges it with `--exclude testdata/`
Then the judge doesn't run, lagniappe says nothing was left to judge, records the run as skipped and exits 2

## Tasks

- [x] **TASK-1**: Add `--exclude` to `gumbo lagniappe`, filter the diff by file and list what was left out in the run record. Covers: REQ-EXC-001, REQ-EXC-002, REQ-EXC-003, REQ-EXC-004, REQ-EXC-005, REQ-EXC-006

## Ruling

Ruled 2026-12-08 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves. Antigravity approved the draft with notes; the clarified
text was approved again, and its notes on scenario wording were applied before ruling.
