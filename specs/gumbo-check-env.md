---
id: SPEC-gumbo-check-env
title: Run the checks away from the person's credentials
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# Run the checks away from the person's credentials

## Intent

The author writes code, and the locked checks run it as the person's own account. Today the checks
get the person's home folder and environment, less AI API keys: SSH keys, the GitHub CLI's login,
cloud credentials and tokens in variables are all within reach of a test the author wrote, whether
through a model's mistake or text injected into what it read. Before any sandbox, the cheap step
that works on every platform is to run each check with a home folder of its own and without
credential variables, so tools that look for credentials in the usual places find none. It isn't
a sandbox: a process that knows a file's full path can still read it, and the network stays open.
Go's caches stay the person's, so builds stay fast; a project whose checks need the real home folder
opts out with `--real-home`, chosen by the person running Gumbo, and each run record says which way
its checks ran. The owner put this step in the roadmap's Now (2026-12-14).

## Not in scope

- The author's and the judge's own environments, which need the person's login.
- Hooks that run checks inside the author's session.
- Blocking file paths or the network, which needs a sandbox.
- Caches of tools other than Go.
- Cleaning up after Gumbo itself is killed mid-check.

## Requirements

- **REQ-CEN-001**: Where `--real-home` isn't given, Gumbo shall, for each check it runs, give the check a home folder that Gumbo made empty for that check, in the `HOME` variable and, on Windows, in `USERPROFILE`, `APPDATA` and `LOCALAPPDATA`.
- **REQ-CEN-002**: Where `--real-home` isn't given, Gumbo shall, for each check it runs, remove from the check's environment `SSH_AUTH_SOCK`, `GOOGLE_APPLICATION_CREDENTIALS`, every variable whose name starts with `AWS_`, `AZURE_` or `GH_`, and every variable whose name ends in `_TOKEN`, `_SECRET`, `_PASSWORD`, `_API_KEY` or `_ACCESS_KEY`, in any letter case.
- **REQ-CEN-003**: Where `--real-home` isn't given and Go is installed, Gumbo shall give each check the `GOPATH`, `GOCACHE` and `GOMODCACHE` that `go env` reports for the person, so the check's build reuses the person's caches.
- **REQ-CEN-004**: When a check ends, whether it passed, failed or timed out, Gumbo shall remove the home folder it made for it.
- **REQ-CEN-005**: Where `--real-home` is given to `gumbo dispatch`, `gumbo intake` or `gumbo checks`, Gumbo shall run the checks with the person's own home folder and environment, less the AI API keys that `engine.CleanEnv` removes.
- **REQ-CEN-006**: The run record of each attempt shall say whether its checks ran with a separate home folder or with the person's own.
- **REQ-CEN-007**: Where `--real-home` isn't given, Gumbo shall, for each check it runs, remove from the check's environment `XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_STATE_HOME`, `KUBECONFIG`, `DOCKER_CONFIG`, `GNUPGHOME`, `CLOUDSDK_CONFIG`, `GIT_CONFIG_GLOBAL`, `NETRC` and `NPM_CONFIG_USERCONFIG`, in any letter case.
- **REQ-CEN-008**: Where `--real-home` isn't given and Gumbo runs on Windows, Gumbo shall, for each check it runs, set `HOMEDRIVE` to the drive of the check's home folder and `HOMEPATH` to the rest of its path.

## Scenarios

### SCN-001: A check can't find the person's credentials

Covers: REQ-CEN-001, REQ-CEN-002, REQ-CEN-006, REQ-CEN-007, REQ-CEN-008

Given an environment holding `HOME`, `KUBECONFIG`, `GH_TOKEN`, `AWS_SECRET_ACCESS_KEY`, `NPM_TOKEN`, `SSH_AUTH_SOCK` and `PATH`, and a check that prints its environment and lists its home folder
When a dispatch runs the check
Then the home folder is empty and isn't the person's, none of the credential variables nor `KUBECONFIG` is set, `PATH` is, and the run record says the checks ran with a separate home

### SCN-002: Go builds stay fast

Covers: REQ-CEN-003, REQ-CEN-004

Given Go installed with a warm build cache
When a dispatch runs `go test ./...` as a check
Then the check uses the person's `GOCACHE` and `GOMODCACHE`, and after the check the home folder Gumbo made is gone

### SCN-003: A project that needs the real home

Covers: REQ-CEN-005, REQ-CEN-006

Given a project whose checks read a registry login from the person's home folder
When `gumbo dispatch --real-home` runs
Then the checks get the person's home folder, and the run record says so

## Tasks

- [ ] **TASK-1**: Run checks with a home folder of their own and without credential variables, with `--real-home` to opt out. Covers: REQ-CEN-001, REQ-CEN-002, REQ-CEN-003, REQ-CEN-004, REQ-CEN-005, REQ-CEN-006, REQ-CEN-007, REQ-CEN-008

## Ruling

Ruled 2026-12-14 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves; Antigravity approved this text. The owner ruled the
positioning and put this work in the roadmap's Now the same day.
