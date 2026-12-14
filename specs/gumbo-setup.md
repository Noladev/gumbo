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
- **REQ-SET-006**: The planned ruleset shall require every status check that reported on the default branch's latest commit to pass, with the branch up to date.
- **REQ-SET-007**: Where the repository has two or more people with write access, the planned ruleset shall require one approval, and the approval of someone other than the last pusher.
- **REQ-SET-008**: Where only one person has write access, the planned ruleset shall require one approval and let the repository admin role bypass it for pull requests only, and the plan shall say that Scorecard's Branch-Protection check counts the bypass against the repository.
- **REQ-SET-009**: If the repository already has a rule stricter than the planned one, such as more required approvals, then `gumbo setup` shall keep the stricter rule and say so.
- **REQ-SET-010**: If the repository is private and its plan doesn't offer rulesets, then `gumbo setup` shall plan no ruleset, say that branch rules need a paid plan or a public repository, and still exit 0.
- **REQ-SET-011**: If the forge refuses a change during `--apply`, then `gumbo setup` shall name the change and the forge's reason, make no further changes, and exit 1.
- **REQ-SET-012**: If no status check reported on the default branch's latest commit, then the plan shall require no check and say that checks can be required once CI has run.

## Scenarios

### SCN-001: A new team repository

Covers: REQ-SET-001, REQ-SET-002, REQ-SET-003, REQ-SET-004, REQ-SET-005, REQ-SET-006, REQ-SET-007

Given a fake forge with a public repository, no rules, two writers, and a check named `test` on the default branch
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

Given a private repository whose plan doesn't offer rulesets, and a public repository whose CI has never run
When `gumbo setup` runs on each
Then the first plans no ruleset, says branch rules need a paid plan or a public repository, and exits 0, and the second requires no check and says checks can be required once CI has run

## Tasks

- [x] **TASK-1**: Add `gumbo setup`: read the repository's rules, writers and checks, plan the ruleset, and apply it with `--apply`. Covers: REQ-SET-001, REQ-SET-002, REQ-SET-003, REQ-SET-004, REQ-SET-005, REQ-SET-006, REQ-SET-007, REQ-SET-008, REQ-SET-009, REQ-SET-010, REQ-SET-011, REQ-SET-012

## Sources

- OpenSSF Scorecard checks, Branch-Protection and Code-Review: https://github.com/ossf/scorecard/blob/main/docs/checks.md
- OpenSSF Open Source Project Security Baseline (controls AC-03, QA-03, QA-06, QA-07): https://baseline.openssf.org/
- GitHub, about rulesets and their availability by plan: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets

## Ruling

Ruled 2026-12-14 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves; Antigravity approved this text. The owner ruled the approval rule for a single owner, that setup works on new and existing repositories, plans first and never loosens a setting, and that a free private repository gets what is free with a warning.
