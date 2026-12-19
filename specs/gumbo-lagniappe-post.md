---
id: SPEC-gumbo-lagniappe-post
title: Post the verdict on the pull request
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# Post the verdict on the pull request

## Intent

A person who runs `gumbo lagniappe` on a branch reads the verdict in a terminal, and nothing
reaches the pull request, so reviewers and other bots can't see what the judge said. `--post PR`
puts the verdict on the pull request as a comment and sets a commit status on the commit it
judged, beside CI. It posts only when the judged change is the pull request's head commit, so a
verdict never lands on code it didn't see.

## Not in scope

- GitHub check runs, which need a GitHub App.
- Posting from dispatch, whose pull request description already holds its evidence.
- Forges other than GitHub.
- Updating an earlier comment: each run adds a new one.

## Requirements

- **REQ-PST-001**: Where `--post N` is given, `gumbo lagniappe` shall post the verdict as a comment on pull request N, holding the decision (or that there was no verdict, and why), the reasons, the notes, the engine, the spec's path and the excluded files.
- **REQ-PST-002**: Where `--post N` is given, `gumbo lagniappe` shall set a commit status named `gumbo/lagniappe` on the judged commit: `success` for an approval, `failure` for a veto, and `error` for no verdict.
- **REQ-PST-003**: If `--post N` is given and the judged commit isn't pull request N's head commit, then `gumbo lagniappe` shall post nothing, shall say why, and shall still print the verdict and exit as it would without `--post`.
- **REQ-PST-004**: Where `--post N` is given, `gumbo lagniappe` shall refuse with a usage error unless `--base` is given, since only then is the judged commit known.
- **REQ-PST-005**: The posted comment shall not hold token counts, allowance windows or the model's raw output.
- **REQ-PST-006**: If posting fails, then `gumbo lagniappe` shall say so and still exit with the verdict's status.

## Scenarios

### SCN-001: A veto on the pull request

Covers: REQ-PST-001, REQ-PST-002, REQ-PST-005

Given a fake forge where pull request 7's head is the checked-out commit, and a judge that vetoes with two reasons
When `gumbo lagniappe --base main --post 7` runs
Then pull request 7 gets a comment with the veto, both reasons, the engine and the spec, without token counts, and the commit gets a `failure` status named `gumbo/lagniappe`

### SCN-002: The branch moved

Covers: REQ-PST-003, REQ-PST-004

Given pull request 7's head is a newer commit than the one checked out
When `gumbo lagniappe --base main --post 7` runs, and when `--post 7` is given with `--diff`
Then the first prints its verdict, posts nothing and says the pull request has moved, and the second is a usage error

### SCN-003: The forge is down

Covers: REQ-PST-006

Given a judge that approves and a forge that fails every call
When `gumbo lagniappe --base main --post 7` runs
Then it says the post failed and exits 0

## Tasks

- [ ] **TASK-1**: Add `--post` to `gumbo lagniappe`: a comment, a commit status, and the head-commit check. Covers: REQ-PST-001, REQ-PST-002, REQ-PST-003, REQ-PST-004, REQ-PST-005, REQ-PST-006

## Ruling

Ruled 2026-12-14 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves; Antigravity approved this text.
