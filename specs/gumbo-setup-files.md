---
id: SPEC-gumbo-setup-files
title: Starter files for a protected repository
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# Starter files for a protected repository

## Intent

Two files make the protected defaults hold: a Dependabot config keeps the repository's GitHub
Actions up to date (OpenSSF Scorecard's Dependency-Update-Tool and Pinned-Dependencies checks),
and a CODEOWNERS entry for `/.github/` puts workflow changes, the riskiest a coding agent can make,
in front of a named owner (GitHub's Actions security guidance). `gumbo setup` writes them where
they're missing, into the working tree for the person to review and commit. Files whose content
is the owner's own choice, a licence, a security policy and contribution rules, it only lists.

## Not in scope

- Committing, pushing or opening a pull request for the files.
- Changing files that already exist.
- Dependency ecosystems other than GitHub Actions.

## Requirements

- **REQ-SFL-001**: Where `.github/dependabot.yml` is missing, `gumbo setup` shall plan writing one that updates the `github-actions` ecosystem weekly.
- **REQ-SFL-002**: Where `.github/CODEOWNERS` is missing, `gumbo setup` shall plan writing one that makes the person running it the owner of `/.github/` and of the CODEOWNERS file itself.
- **REQ-SFL-003**: Where `--apply` is given, `gumbo setup` shall write the planned files to the working tree and say that they need to be committed.
- **REQ-SFL-004**: The `gumbo setup` command shall not overwrite, commit or push any file.
- **REQ-SFL-005**: The plan shall list as the owner's to add each of a licence file, `SECURITY.md` and `CONTRIBUTING.md` that the repository lacks.

## Scenarios

### SCN-001: Missing files are written

Covers: REQ-SFL-001, REQ-SFL-002, REQ-SFL-003, REQ-SFL-005

Given a working tree without `.github/dependabot.yml`, `.github/CODEOWNERS`, a licence or `SECURITY.md`, run by the user `octo`
When `gumbo setup --apply` runs
Then both files are written, CODEOWNERS names `@octo` for `/.github/` and for itself, the output says to commit them, and it lists a licence and `SECURITY.md` as the owner's to add

### SCN-002: Existing files are left alone

Covers: REQ-SFL-004

Given a working tree with its own `.github/CODEOWNERS`
When `gumbo setup --apply` runs
Then that file is unchanged, and no commit is made

## Tasks

- [ ] **TASK-1**: Plan and write the starter files in `gumbo setup`, and list the owner's files. Covers: REQ-SFL-001, REQ-SFL-002, REQ-SFL-003, REQ-SFL-004, REQ-SFL-005

## Sources

- OpenSSF Scorecard checks: https://github.com/ossf/scorecard/blob/main/docs/checks.md
- GitHub, security hardening for GitHub Actions (CODEOWNERS for workflows): https://docs.github.com/en/actions/security-for-github-actions/security-guides/security-hardening-for-github-actions

## Ruling

Ruled 2026-12-14 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves; Antigravity approved this text. The owner ruled the approval rule for a single owner, that setup works on new and existing repositories, plans first and never loosens a setting, and that a free private repository gets what is free with a warning.
