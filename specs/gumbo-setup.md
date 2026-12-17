---
id: SPEC-gumbo-setup
title: Set a repository up with protected defaults
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# Set a repository up with protected defaults

## Intent

A factory is only as safe as the repository it writes to. On a new GitHub repository nothing stops
a direct push to `main`, a force push, or a merge with failing checks, and most small teams never
change that. `gumbo setup` gives a repository, new or existing, one ruleset on its default branch
built from published guidance: the OpenSSF Scorecard Branch-Protection and Code-Review checks, and
the OpenSSF baseline's access-control and quality controls. Every change goes through a pull
request on a feature branch, and checks must pass. It shows its plan first and changes nothing
until asked, and it never weakens a rule that is already stricter.

The owner ruled the approval rule (2026-12-14). GitHub doesn't let a pull request's author approve
it, and Gumbo opens pull requests under its operator's account, so with one person a required
approval would block every merge. A team gets one required approval; a single owner gets a bypass
for pull requests only, and Gumbo says that Scorecard counts it against the repository.

## Not in scope

- Forges other than GitHub, and organisation-wide rulesets.
- Repository settings outside the ruleset, security features and files; a separate spec covers them.
- Creating the repository.
- Removing rules or bypasses Gumbo didn't add.
- Classic branch protection; Gumbo adds its ruleset beside it.

## Requirements

- **REQ-SET-001**: When `gumbo setup` runs without `--apply`, it shall print each change it would make to the current repository's ruleset, and change nothing.
- **REQ-SET-002**: Where `--apply` is given, `gumbo setup` shall make the changes it plans, and print each one it made.
- **REQ-SET-003**: The planned ruleset, named `gumbo`, shall target the default branch and block its deletion and force pushes to it.
- **REQ-SET-004**: The planned ruleset shall require a pull request before merging, dismiss approvals when new commits are pushed, and require review conversations to be resolved.
- **REQ-SET-005**: The planned ruleset shall require linear history.
- **REQ-SET-006**: The planned ruleset shall require every check run created by the GitHub Actions app, and every commit status, that reported on the head commit of the most recently updated pull request into the default branch that has any such check, among its 30 most recently updated open or closed ones, counting a check whatever its result, to pass, with the branch up to date.
- **REQ-SET-007**: Where the repository has two or more people with write access, the planned ruleset shall require one approval, and the approval of someone other than the last pusher.
- **REQ-SET-008**: Where only one person has write access, the planned ruleset shall require one approval and let the repository admin role bypass it for pull requests only, and the plan shall say that Scorecard's Branch-Protection check counts the bypass against the repository.
- **REQ-SET-009**: If the repository already has a rule stricter than the planned one, such as more required approvals, then `gumbo setup` shall keep the stricter rule and say so.
- **REQ-SET-010**: If the repository is private and its plan doesn't offer rulesets, then `gumbo setup` shall plan no ruleset, say that branch rules need a paid plan or a public repository, and still exit 0.
- **REQ-SET-011**: If the forge refuses a change during `--apply`, then `gumbo setup` shall name the change and the forge's reason, make no further changes, and exit 1.
- **REQ-SET-012**: If no check run created by the GitHub Actions app and no commit status reported on the head commit of any of the 30 most recently updated open or closed pull requests into the default branch, then the plan shall require no check and say that checks can be required once CI has run on a pull request.
- **REQ-SET-013**: The plan shall name each check run created by another app on the head commit REQ-SET-006 reads, or, where REQ-SET-012 applies, on the latest of those pull requests, with the app, as not required, and say that a person can require it by hand.

## Scenarios

### SCN-001: A new team repository

Covers: REQ-SET-001, REQ-SET-002, REQ-SET-003, REQ-SET-004, REQ-SET-005, REQ-SET-006, REQ-SET-007

Given a fake forge with a public repository, no rules, two writers, and a GitHub Actions check run named `test` on the head commit of a pull request into the default branch
When `gumbo setup` runs, and then `gumbo setup --apply`
Then the first prints the planned ruleset and changes nothing, and the second creates a ruleset on the default branch with no deletion, no force push, a pull request, one approval by someone other than the last pusher, stale approvals dismissed, conversations resolved, linear history and `test` required

### SCN-002: One owner

Covers: REQ-SET-008

Given a public repository with one writer
When `gumbo setup` runs
Then the plan requires one approval, lets the admin role bypass it for pull requests only, and warns that Scorecard counts the bypass

### SCN-003: Stricter rules stay

Covers: REQ-SET-009, REQ-SET-011

Given a repository whose ruleset already requires two approvals, and a forge that refuses the second change of the plan
When `gumbo setup --apply` runs
Then two approvals stay, the output says so, and it names the refused change and exits 1 without making the changes after it

### SCN-004: What can't be set yet

Covers: REQ-SET-010, REQ-SET-012

Given a private repository whose plan doesn't offer rulesets, and a public repository whose CI has never run on a pull request
When `gumbo setup` runs on each
Then the first plans no ruleset, says branch rules need a paid plan or a public repository, and exits 0, and the second requires no check and says checks can be required once CI has run on a pull request

### SCN-005: A check that runs only on the default branch isn't required

Covers: REQ-SET-006

Given a repository whose latest pull request into the default branch reported GitHub Actions check runs `test` and `build`, and whose default branch's latest commit also reported `update-go_modules-graph`, a job that runs only on pushes to the default branch
When `gumbo setup` plans
Then it requires `test` and `build` and not `update-go_modules-graph`, and a second `gumbo setup` after `--apply` plans no change to the required checks

### SCN-006: Another app's check isn't required

Covers: REQ-SET-006, REQ-SET-013

Given a pull request into the default branch whose head commit has check runs `test` from the GitHub Actions app and `CodeRabbit` from the `coderabbitai` app, and a commit status `ci/circleci`
When `gumbo setup` plans
Then it requires `test` and `ci/circleci`, not `CodeRabbit`, and names `CodeRabbit` from `coderabbitai` as not required, which a person can require by hand

## Tasks

- [x] **TASK-1**: Add `gumbo setup`: read the repository's rules, writers and checks, plan the ruleset, and apply it with `--apply`. Covers: REQ-SET-001, REQ-SET-002, REQ-SET-003, REQ-SET-004, REQ-SET-005, REQ-SET-007, REQ-SET-008, REQ-SET-009, REQ-SET-010, REQ-SET-011
- [ ] **TASK-2**: Take the required checks from pull requests, not the default branch, and only from CI (amendments 2026-12-15 and 2026-12-17, issues #71 and #86). Covers: REQ-SET-006, REQ-SET-012, REQ-SET-013

## Amendment (2026-12-15)

Running `gumbo setup --apply` on Gumbo's own repository found that checks taken from the default
branch's latest commit can include a job that never runs on a pull request: turning on Dependabot,
which SPEC-gumbo-setup-settings does, starts GitHub's dependency-graph job, `update-go_modules-graph`, on pushes to the
default branch only. Requiring it would block every pull request on a check that never reports, and
a second `gumbo setup` planned to do just that (issue #71). REQ-SET-006 and REQ-SET-012 now take
the checks from a recent pull request's head commit, where CI runs the checks a pull request has
to pass, and moved to TASK-2.

## Amendment (2026-12-17)

Running the amended `gumbo setup` on Gumbo's own repository found the next gap: the CodeRabbit app,
an AI reviewer, posts a check run on every pull request, so setup planned to require it. A review
app's check doesn't always finish: on 2026-12-16 CodeRabbit skipped one of Gumbo's pull requests
with "No files to review", and it is rate-limited per account. Requiring it would block merges for
reasons that have nothing to do with the code passing its tests. REQ-SET-006 and REQ-SET-012 now
take only the checks CI reports, GitHub Actions' check runs and commit statuses (which other CI
services post), and REQ-SET-013 names any other app's check in the plan so a person can choose to
require it (issue #86). TASK-2 is open again for them.

## Sources

- OpenSSF Scorecard checks, Branch-Protection and Code-Review: https://github.com/ossf/scorecard/blob/main/docs/checks.md
- OpenSSF Open Source Project Security Baseline (controls AC-03, QA-03, QA-06, QA-07): https://baseline.openssf.org/
- GitHub, about rulesets and their availability by plan: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets

## Ruling

Ruled 2026-12-14 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves; Antigravity approved this text. The owner ruled the approval rule for a single owner, that setup works on new and existing repositories, plans first and never loosens a setting, and that a free private repository gets what is free with a warning.

The amendment of 2026-12-15 was ruled by delegate the same day, under the same standing
instruction, after the owner asked for it; Antigravity approved it after a first veto for SCN-001,
which still put the check on the default branch.

The amendment of 2026-12-17 was ruled by delegate the same day, under the same standing
instruction, after the owner asked for it; Antigravity approved it, and its notes on wording are
folded in. Two notes stay open: a third-party CI that reports through its own app's check runs is
named as not required rather than required, and pinning each required check to its source app is
left for later.
