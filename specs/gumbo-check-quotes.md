---
id: SPEC-gumbo-check-quotes
title: Check lines with quotes work on Windows
status: ruled
owner: Noladev
date: 2026-12-15
decisions: []
---

# Check lines with quotes work on Windows

## Intent

On Windows Gumbo runs each check line with `cmd /C` and the line as one argument. Go writes that
argument into the command line with backslashes before its inner quotes, a convention `cmd.exe`
doesn't read, so a check line such as `dir /b "C:\path"` or `go test -run "A|B"` fails under Gumbo
while the same line works typed at `cmd`'s own prompt. Found while testing the separate check
environment (issue #42). Setting the whole command line to `cmd /S /C "<line>"` instead, which `cmd`
reads by removing the outer pair of quotes and running what is left as typed, fixed it in a test on
2026-12-15: `dir /b "C:\Windows\System32\drivers\etc" | findstr hosts` failed the old way and passed
this way, and a line without quotes ran the same both ways. Every line Gumbo runs through the shell
goes the same way, so the fix covers the locked checks, `gumbo checks --run` and a spec's tasks
command alike. The roadmap then lists the item as done.

## Not in scope

- Changing how lines run on macOS and Linux, where `sh -c` already reads them as written.
- PowerShell as the shell for check lines.
- How the author's engine matches allowed command lines.
- Lines with line breaks, which a check line can't hold, or unbalanced quotes, which `cmd` rejects typed at its prompt too.

## Requirements

- **REQ-QOT-001**: Where Gumbo runs on Windows, it shall run each line it runs through the shell with the process command line set to `cmd /S /C "` followed by the line exactly as written, then `"`, with no escaping added to the line, and record the line as written as the check's command.
- **REQ-QOT-002**: Where Gumbo runs on macOS or Linux, it shall keep running each such line with `sh -c` and the line as written.
- **REQ-QOT-003**: The Now item in docs/ROADMAP.md on check lines with quotes on Windows shall move to its list of what is done, naming issue #42.

## Scenarios

### SCN-001: Quotes reach cmd

Covers: REQ-QOT-001

Given a Windows machine, a folder holding a subfolder named `two words` with a file `x.txt` in it, and the check line `dir /b "two words" | findstr x.txt`
When Gumbo runs the line as a check in that folder
Then the check passes, and the check's recorded command is the line as written

### SCN-002: Plain lines are unchanged

Covers: REQ-QOT-001, REQ-QOT-002

Given the check lines `go version` and `echo plain`
When Gumbo runs them on each platform
Then both pass and print what they print when typed at the platform's shell

### SCN-003: The roadmap keeps up

Covers: REQ-QOT-003

Given docs/ROADMAP.md
When a reader looks at Now
Then the item on check lines with quotes is listed as done, with #42

## Tasks

- [x] **TASK-1**: Run Windows shell lines with the raw command line, and update the roadmap. Covers: REQ-QOT-001, REQ-QOT-002, REQ-QOT-003

## Ruling

Ruled by delegate on 2026-12-15, under the owner's standing instruction to rule factory specs that
a cross-family lagniappe review approves, after the owner asked for this spec. Antigravity approved
it; its notes are folded in.
