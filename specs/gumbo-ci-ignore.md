---
id: SPEC-gumbo-ci-ignore
title: CI checks a dispatch doesn't wait for
status: ruled
owner: Noladev
date: 2026-12-07
decisions: []
---

# CI checks a dispatch doesn't wait for

## Intent

Review bots such as CodeRabbit report on a pull request as CI checks, and can take longer than
the tests themselves. A dispatch with `--pr` waits for every check, so a slow bot holds it up, and
a bot's verdict can fail it. `--ci-ignore` names checks a dispatch neither waits for nor judges
by, on `gumbo dispatch` and on `gumbo intake`, which passes it on.

## Not in scope

- Ignoring checks by pattern; names are matched exactly.
- Reading the ignored checks' comments or reviews.
- Changing which checks the repository requires before merging.

## Requirements

- **REQ-CIG-001**: When `--ci-ignore` names checks (comma-separated), the dispatcher shall leave checks with those exact names out of deciding whether CI passed, failed or is still running.
- **REQ-CIG-002**: The evidence shall list each ignored check with the result `ignored`.
- **REQ-CIG-003**: If every check on a push is ignored, then the dispatcher shall treat the pull request as having no CI.
- **REQ-CIG-004**: The `gumbo intake` command shall accept `--ci-ignore` and pass it unchanged to each dispatch.

## Scenarios

### SCN-001: A slow bot is ignored

Covers: REQ-CIG-001, REQ-CIG-002

Given a pull request whose `test` check passes while its `CodeRabbit` check stays pending, and `--ci-ignore CodeRabbit`
When the dispatcher waits for CI
Then CI passes without waiting for CodeRabbit, and the evidence lists CodeRabbit as `ignored`

### SCN-002: Only ignored checks

Covers: REQ-CIG-003

Given a pull request whose only check is `CodeRabbit`, and `--ci-ignore CodeRabbit`
When the dispatcher waits for CI
Then the evidence says there was no CI

### SCN-003: Intake passes it on

Covers: REQ-CIG-004

Given `gumbo intake --ci-ignore CodeRabbit`
When intake dispatches an issue
Then the dispatch ignores CodeRabbit

## Tasks

- [ ] **TASK-1**: Ignore named checks in the dispatcher's CI wait and list them in the evidence. Covers: REQ-CIG-001, REQ-CIG-002, REQ-CIG-003
- [ ] **TASK-2**: Let intake take `--ci-ignore` and pass it to each dispatch. Covers: REQ-CIG-004

## Ruling

Ruled 2026-12-07 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves. Antigravity approved the first draft with notes only.
