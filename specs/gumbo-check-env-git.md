---
id: SPEC-gumbo-check-env-git
title: Checks can't borrow git's credential helper
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# Checks can't borrow git's credential helper

## Intent

SPEC-gumbo-check-env gives each check a home folder of its own and no credential variables. A live
probe on 2026-12-14 (docs/ENGINES.md) found a way around it on Windows: Git for Windows sets
`credential.helper=manager` in the system git config, outside the home folder, so `git credential
fill` inside a check returned the person's github.com token. Turning the system config off
(`GIT_CONFIG_NOSYSTEM`) would also drop Git for Windows' other system settings, such as line
endings, and change how a project's tests behave. Instead Gumbo adds one entry through git's
environment config, which git reads after every config file: an empty `credential.helper`, which
git documents as clearing the list of helpers. The same probe showed this blocks the token and
keeps the system settings. So that no check waits forever on a credential prompt instead, the
environment also turns git's prompts off. A program that asks the operating system's credential store directly
still gets through; only OS-level isolation (roadmap #50 and #61) closes that, and the README says
so. Tracked as issue #74.

## Not in scope

- The author's and the judge's environments, which need the person's login.
- Credential stores other tools read directly, such as the OS keychain or credential manager.
- Runs with `--real-home`, which keep the person's environment by choice (SPEC-gumbo-check-env).
- Helpers set for one URL (`credential.<url>.helper`); Git for Windows sets none by default.

## Requirements

- **REQ-CEG-001**: Where `--real-home` isn't given, Gumbo shall add to each check's environment a git environment-config entry setting `credential.helper` to the empty string, at index n, where n is the `GIT_CONFIG_COUNT` already in the environment (0 when it is unset), and set `GIT_CONFIG_COUNT` to n+1, leaving `GIT_CONFIG_NOSYSTEM` unset.
- **REQ-CEG-002**: Where `--real-home` isn't given, Gumbo shall set `GIT_TERMINAL_PROMPT` to `0` and `GCM_INTERACTIVE` to `never` in each check's environment, so git never stops a check to ask for credentials.
- **REQ-CEG-003**: The README's bullet on the checks' home folder, and the matching bullet in the README text of SPEC-gumbo-readme-micro, shall read: "**The checks Gumbo runs get a home folder of their own** and no credential variables, and git in a check has its general credential helper switched off, so code the author wrote doesn't find your SSH keys, GitHub login or cloud credentials where tools look for them. This isn't a sandbox: a file named by its full path can still be read, a program can still ask your operating system's credential store directly, and the network is open. The author's own runs of the checks, during its turn, still use your environment."

## Scenarios

### SCN-001: No helper, no prompt

Covers: REQ-CEG-001, REQ-CEG-002

Given an environment holding `GIT_CONFIG_COUNT=1` with `GIT_CONFIG_KEY_0=core.autocrlf` and `GIT_CONFIG_VALUE_0=false`
When Gumbo builds a check's environment without `--real-home`
Then `GIT_CONFIG_COUNT` is `2`, entry 0 is unchanged, entry 1 sets `credential.helper` to the empty string, `GIT_TERMINAL_PROMPT` is `0`, `GCM_INTERACTIVE` is `never` and `GIT_CONFIG_NOSYSTEM` isn't set

### SCN-002: A real git finds no helper

Covers: REQ-CEG-001

Given a repository whose local config sets `credential.helper` to `store`
When a check Gumbo runs without `--real-home` runs `git config --get-all credential.helper`
Then the last value git prints is the empty string

### SCN-003: The README says what is left

Covers: REQ-CEG-003

Given the README and SPEC-gumbo-readme-micro
When a reader looks at what runs on their machine
Then the checks' bullet reads as REQ-CEG-003 gives it, in both, and the README test still passes

## Tasks

- [x] **TASK-1**: Add the git entries to the check environment, and update the README and its spec text. Covers: REQ-CEG-001, REQ-CEG-002, REQ-CEG-003

## Ruling

Ruled by delegate on 2026-12-14, under the owner's standing instruction to rule factory specs that
a cross-family lagniappe review approves, after the owner asked for these specs. Antigravity
approved it after a first veto for a requirement its Intent didn't mention; its notes are folded in where they sharpen a requirement.
