---
id: SPEC-gumbo-setup-settings
title: Safe repository settings
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# Safe repository settings

## Intent

Beyond branch rules, a new GitHub repository leaves safeguards off: Dependabot alerts and security
updates aren't on by default, workflow tokens may be able to write, leaked secrets go unnoticed,
there's no private way to report a vulnerability, and merged branches pile up.
`gumbo setup` also plans these settings, from OpenSSF Scorecard (Token-Permissions,
Dependency-Update-Tool, Security-Policy), the OpenSSF baseline (AC-04.01), GitHub's Actions
security guidance and its secret scanning docs. Secret scanning, push protection and private
vulnerability reporting are free only on public repositories, so on a private one Gumbo names them
instead.
It keeps merge methods in line with the ruleset's linear history. Like the ruleset, it plans
first, changes only with `--apply`, and never loosens what is already set.

## Not in scope

- Secret scanning, push protection and private vulnerability reporting on private repositories, even where a paid plan offers them.
- Other settings, such as code scanning, Dependabot version updates, auto-merge and allowed actions.
- Starter files; a separate spec covers them.

## Requirements

- **REQ-SST-001**: The `gumbo setup` command shall plan deleting head branches after they are merged.
- **REQ-SST-002**: Where squash or rebase merges are on, `gumbo setup` shall plan turning merge commits off, to match the ruleset's linear history.
- **REQ-SST-003**: The `gumbo setup` command shall plan read-only default permissions for workflow tokens.
- **REQ-SST-004**: The `gumbo setup` command shall plan that workflows may not create or approve pull requests.
- **REQ-SST-005**: The `gumbo setup` command shall plan turning on Dependabot alerts.
- **REQ-SST-006**: The `gumbo setup` command shall plan turning on Dependabot security updates.
- **REQ-SST-007**: Where the repository is public, `gumbo setup` shall plan turning on secret scanning.
- **REQ-SST-013**: Where the repository is public, `gumbo setup` shall plan turning on push protection for secret scanning.
- **REQ-SST-008**: Where the repository is public, `gumbo setup` shall plan turning on private vulnerability reporting.
- **REQ-SST-009**: Where `--apply` is given, `gumbo setup` shall make the planned setting changes and print each one it made.
- **REQ-SST-010**: When `gumbo setup` runs without `--apply`, it shall print the setting changes it plans and change no setting.
- **REQ-SST-011**: The `gumbo setup` command shall never plan turning a merge method on, turning a safeguard off, or widening token permissions.
- **REQ-SST-015**: If merge commits are the only merge method on, then the plan shall say that the ruleset's linear history needs squash or rebase merges, and leave turning one on to the owner.
- **REQ-SST-014**: The `gumbo setup` command shall say which of its planned settings were already in place.
- **REQ-SST-012**: Where the repository is private, the plan shall name secret scanning, push protection and private vulnerability reporting as not set up, and say why.

## Scenarios

### SCN-001: A fresh public repository

Covers: REQ-SST-001, REQ-SST-002, REQ-SST-003, REQ-SST-004, REQ-SST-005, REQ-SST-006, REQ-SST-007, REQ-SST-008, REQ-SST-009, REQ-SST-013

Given a fake forge with a public repository on GitHub's defaults
When `gumbo setup --apply` runs
Then merged branches are deleted, merge commits are off, workflow tokens are read-only and can't create or approve pull requests, Dependabot alerts and security updates are on, and secret scanning, push protection and private reporting are on, each one printed

### SCN-002: Nothing is loosened

Covers: REQ-SST-010, REQ-SST-011, REQ-SST-012, REQ-SST-014, REQ-SST-015

Given a private repository that allows only squash merges and already has Dependabot alerts on, and a second that allows only merge commits
When `gumbo setup` runs without `--apply` on each
Then nothing changes, the second's plan says linear history needs squash or rebase merges, rebase merges are not planned on, Dependabot alerts are reported as in place, and the plan names secret scanning, push protection and private reporting as not set up on a private repository

## Tasks

- [x] **TASK-1**: Plan and apply the repository settings in `gumbo setup`. Covers: REQ-SST-001, REQ-SST-002, REQ-SST-003, REQ-SST-004, REQ-SST-005, REQ-SST-006, REQ-SST-007, REQ-SST-008, REQ-SST-009, REQ-SST-010, REQ-SST-011, REQ-SST-012, REQ-SST-013, REQ-SST-014, REQ-SST-015

## Sources

- OpenSSF Scorecard checks: https://github.com/ossf/scorecard/blob/main/docs/checks.md
- OpenSSF Open Source Project Security Baseline: https://baseline.openssf.org/
- GitHub, security hardening for GitHub Actions: https://docs.github.com/en/actions/security-for-github-actions/security-guides/security-hardening-for-github-actions
- GitHub, about secret scanning and its availability: https://docs.github.com/en/code-security/secret-scanning/introduction/about-secret-scanning
- GitHub, configuring Dependabot alerts: https://docs.github.com/en/code-security/dependabot/dependabot-alerts/configuring-dependabot-alerts

## Ruling

Ruled 2026-12-14 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves; Antigravity approved this text. The owner ruled the approval rule for a single owner, that setup works on new and existing repositories, plans first and never loosens a setting, and that a free private repository gets what is free with a warning.
