# Engines: bring your own subscription

Gumbo runs on the coding-agent subscriptions you already have. No primitive is written against one
vendor. Each talks to an **engine adapter**, and each person runs on their own engine, plan and login.

## Roadmap

| Stage | Engines | Why |
|---|---|---|
| **Now: prove it** | **Claude Code** (Anthropic plans), **Antigravity** (`agy`, Google AI plans) | The two subscriptions we hold; they let us prove cross-family review on day one |
| Next: the big 3 | **+ Codex CLI** (OpenAI ChatGPT plans) | Completes bring-your-own-subscription for the three major vendors |
| Later: open and local | Open-weights and local models through an open harness (e.g. OpenCode or goose against a local or self-hosted model) | No vendor quota at all; the budget becomes your own compute and time |

**Rule for "now":** nothing in a primitive may assume Claude Code or Antigravity. If it only works
with one, it goes behind the adapter or it doesn't ship.

## Platforms

**Everything Gumbo ships runs natively on every platform its supported engines run on.** Today that's
macOS, Linux and Windows (native and WSL), on x86_64 and ARM. People use these tools wherever the
tools run, and guardrail hooks fire on every tool call inside their own session, so a hook that
needs WSL or a runtime they don't have is a broken guardrail.

**Isolation features are optional.** A sandbox profile (container with restricted network) may need a
container runtime; nothing else in Gumbo may.

Gumbo's tooling is written in **Go** for this reason: one static binary per platform, no runtime to
install, fast enough to run on every tool call, cross-compiled from one machine.

## Two layers of "support"

Supporting an engine means two different things, and Gumbo handles them separately:

1. **The engine adapter** (Gumbo calls the engine). Used when a primitive runs an agent headless:
   the dispatcher running an author, lagniappe running a judge.
2. **The host experience** (the person drives Gumbo *from* the engine). Skills, commands, hooks
   and plugins, so using Gumbo inside Claude Code or Antigravity feels native.

### 1. Engine adapter contract (draft)

Every adapter is a small module that answers the same questions in the same JSON shapes:

| Operation | Input | Output |
|---|---|---|
| `describe` | – | Engine id, version, models available, features supported (structured output, read-only mode, sandbox, resume, remote runs) |
| `run` | Prompt, working directory, mode (`read-only` / `edit`), model, effort, timeout, turn cap, optional JSON schema | Status, final text, structured result (validated by Gumbo, never trusted), turns, duration, usage, denied actions, conversation id |
| `budget` | – | Remaining allowance per pool and window (e.g. 5-hour and weekly), or `unknown`, in one normalized shape |
| `resume` | Conversation id + prompt | Same as `run` |

What adapters must normalize, because engines differ:

- **Success is not success.** An engine may report success with no result (we saw Antigravity
  do this when a needed action was denied). The adapter reports what happened; Gumbo decides.
- **Read-only is enforced by the engine's own mode**, not by asking nicely in the prompt.
- **Budget may be unknown.** An adapter that can't read remaining quota says so, and Gumbo falls
  back to counting its own runs.
- **Local engines report budget in their own units** (tokens or wall-clock time). The ledger stores
  units alongside numbers rather than pretending everything is a percentage.

### 2. Host experience: first-class in each engine

"First-class" means a person living in either tool gets the same Gumbo: same skills, same commands,
same guardrails, installed the way that tool installs things. Strategy: **one source, generated
per-host packaging**. We write each artifact once and a build step emits each host's dialect.

Research as of 2026-12-05 (Claude Code ~v2.1.3xx, Antigravity CLI 1.5.x). Rows marked *verified*
were tested on a real install; the rest are from vendor docs.

| Surface | Claude Code | Antigravity | Gumbo's approach |
|---|---|---|---|
| Instructions | `CLAUDE.md` (+ `@imports`, `.claude/rules/` with `paths:`); reads `AGENTS.md` only if no `CLAUDE.md` exists | `AGENTS.md` / `GEMINI.md`, `.agents/rules/` with `trigger:`; ignores `CLAUDE.md`; ~20k-token rule budget | **`AGENTS.md` is the source.** `CLAUDE.md` is one line: `@AGENTS.md`. Path-scoped rules generated in both dialects |
| Skills | `.claude/skills/`; many extra frontmatter fields | `.agents/skills/`; `name` + `description` documented | **Agent Skills spec only** in the source; build mirrors into both folders; Claude-only fields added only in the Claude build |
| Commands | Skills are slash commands | Skills are slash commands; workflows migrating to skills | Same skills. Don't rely on `$ARGUMENTS` substitution (lost in conversion) |
| Hooks | 34 events; exit-code or JSON decisions; snake_case input; tool names `Bash`, `Edit`… | 6 events (SessionStart, Pre/PostToolUse, Pre/PostInvocation, Stop); JSON decisions only; camelCase input; `run_command`, `edit_file`… | **One hook script per guardrail** with a thin dialect adapter (detect payload, map tool names, answer in JSON). Guardrails use only the 6 shared events |
| Plugins | `.claude-plugin/plugin.json`, marketplaces | `plugin.json` / `.antigravity-plugin/`; installs from GitHub URL; *verified:* recognizes Claude plugins and converts them on install | **One repo, two manifests**, both validated in CI (`claude plugin validate`, `agy plugin validate --strict`). Don't depend on the converter |
| Subagents | `.claude/agents/*.md` | `.agents/agents/*.md` | Shared body, generated frontmatter per host |
| MCP | `.mcp.json` | `mcp_config.json` | Generated from one `mcpServers` source; HTTP only (no SSE) |
| Permissions | `permissions.allow/deny/ask`, `Bash(git *)`; modes incl. `plan` | `permissions.allow/deny/ask`, `command(git)`; modes `plan` / `accept-edits` / `auto` | One policy source, generated per host; the judge always runs read-only |
| Headless | `-p`, JSON, `--json-schema`, `--max-turns`, `--allowedTools` | *verified:* `-p`, JSON, `--json-schema`, `--mode plan`; no turn cap; reports success even when a needed action was denied | Adapter normalizes; Gumbo enforces timeouts and validates every result |
| Background & schedule | Cloud sessions and cloud scheduled tasks; GitHub-event triggers; open PRs; GitHub Action on subscription token | Remote Agents (personal Pro/Ultra), `/schedule`, `/automation`; no GitHub-event triggers or Action documented | Gumbo's dispatcher is the common scheduler; each host's cloud runner is an optional backend |
| Quota visibility | Statusline input `rate_limits` (5-hour, 7-day: used %, reset time); Agent SDK `rate_limit_event`; no CLI subcommand | *verified:* `agy usage` prints remaining % per pool (Gemini; Claude and GPT) per 5-hour and weekly window (undocumented, so pin and probe); statusline `quota` | Ledger reads both; statusline capture is the shared fallback |
| Telemetry | Native OpenTelemetry | None native | Telemetry emitted from Gumbo's own hooks and run records, same for both |
| Team admin | Managed settings, Team/Enterprise admin | No org controls on personal plans | Team policy lives **in the repo** (versioned config), so it works the same everywhere |

### Parity rules

1. **The lowest common denominator is the contract; extras are progressive.** Guardrails must work
   on the 6 hook events both hosts share. Claude-only extras (more events, OTel) may add richness,
   never correctness.
2. **Generated, never hand-synced.** One source; a build emits both hosts' files; CI fails if the
   generated files drift.
3. **Both hosts in CI.** Every primitive's plugin validates against both hosts' validators, and
   the end-to-end smoke test runs once per engine.
4. **Verify undocumented behavior at runtime.** `agy usage` and the plugin converter work today but
   aren't documented; adapters probe them and degrade to "unknown", never to a crash or a guess.

## What we verified so far

**Both hosts, same plugin (2026-12-05).** One generated plugin folder: the `gumbo-hello` skill
answers, allowed shell commands run, and the `no-verify` guard blocks `git commit --no-verify` with
Gumbo's reason, in Claude Code 2.1.337 (`--plugin-dir`) and Antigravity CLI 1.5.24.

**After-tool feedback (2026-12-07).** The two hosts take PostToolUse answers differently, and
both shapes were probed live before [check-after-edit](../specs/gumbo-check-hook.md) was built:

- Claude Code 2.1.337 shows `{"decision":"block","reason":R}` to the model; the tool's result stands.
- Antigravity CLI 1.5.25 parses hook output as strict protojson: one unknown field (`decision`,
  `additionalContext`) voids the whole answer, logged only in `cli.log`. `{"overwriteResult":T}`
  replaces the tool result the model sees, so Gumbo sends the original `result` plus its report.
  `{}` means nothing to add.
- Hooks run with the agent's PATH. On Windows from Git Bash, a `C:/...` entry in PATH splits at
  the colon; put tool folders on PATH in the platform's own form.
- Long prompts. Windows caps a command line at 32,767 characters, so a review prompt holding a
  large diff can't be an argument. Gumbo gives Claude Code its prompt on stdin (`claude -p` reads
  it there). The Antigravity CLI (1.5.25) can't read a plain prompt from stdin (`-p -` is taken as
  the prompt "-"), so a prompt over 16,000 characters goes in a temporary file, added with
  `--add-dir`, that the agent is told to read. Verified live with a 40 KB diff review.

**Requirements this turned up for the dispatcher:**

- **Scrub the host's environment before starting an engine.** Run from inside a Claude Code
  session, a child `claude` inherits the host's variables (`ANTHROPIC_BASE_URL`,
  `CLAUDE_CODE_SIMPLE`, `CLAUDECODE`, host auth-refresh and session variables) and behaves like a
  child of the host instead of a normal CLI. Adapters start engines with those removed.
- **Subscription logins expire and eventually can't be renewed.** `describe` must detect this and
  say "login expired: run `claude auth login`" before a run, not fail mid-run. Unattended runs use
  `claude setup-token` (`CLAUDE_CODE_OAUTH_TOKEN`), which lasts a year.

**The engine adapter (Claude Code 2.1.337, Antigravity CLI 1.5.25, 2026-12-05).** `internal/engine`
runs both headless behind one contract, and `gumbo engines` reports what's ready.

- **Structured answers:** with `--json-schema`, both CLIs put the parsed answer in a
  `structured_output` field of their JSON output. The adapter reads that, never prose.
- **Subscription check:** `claude auth status` reports `authMethod` and `loginExpiresAt`. The adapter
  refuses to run Claude Code unless the method is `claude.ai`, and reports an expired login before
  a run. It also starts every engine with all `ANTHROPIC_*`, `CLAUDE*` and model API-key variables
  removed, keeping only `CLAUDE_CODE_OAUTH_TOKEN` and `CLAUDE_CONFIG_DIR`.
- **Antigravity allow rules match exact command lines.** In `--settings`, `command(roux check)`
  allows exactly `roux check`; `command(Get-ChildItem)`, `command(Get-ChildItem*)` and
  `command(Get-ChildItem *)` didn't match `Get-ChildItem -Force`. So skills that run commands in
  headless Antigravity must name exact command lines, and the project's AGENTS.md should tell the
  agent to use file tools for reading.
- **A denial ends Antigravity's turn but still reports `SUCCESS`**, with `denied_actions` listing
  what was refused. The adapter turns any denial into an error. Claude Code reports denials in
  `permission_denials` and keeps going.

**Antigravity hook decisions (CLI 1.5.24, 2026-12-05).** A `PreToolUse` hook must answer, and the
answers don't mean what you'd guess:

| Hook answer | Effect |
|---|---|
| `{"decision":"deny","reason":...}` | Blocks the call; the agent sees the reason |
| `{"decision":"ask"}` | Hands the call to the user's normal permission flow. **Gumbo's "no objection"** |
| `{}` | **Denies** the call, with an empty reason |
| `{"decision":"allow"}` | Auto-approves, bypassing the user's permissions. Gumbo never sends it |

**Re-probed on CLI 1.5.31 and Claude Code 2.1.337 (2026-12-14).** The table above no longer holds
on 1.5.31; Antigravity's changelog changed hook meanings in 1.5.25, 1.5.27 and 1.5.30. Each row is
one `agy -p` or `claude -p` run in a throwaway repository, running a command its settings allow:

| Hook answer | Antigravity 1.5.31 | Claude Code 2.1.337 |
|---|---|---|
| deny | Blocked; the agent sees the reason. `agy` still exits 0 and `denied_actions` is empty, so only the reply says so | Blocked; listed in `permission_denials` |
| `{"decision":"ask"}` (Gumbo's "no objection") | The allowed command runs | n/a |
| `{}` | The allowed command runs (it denied on 1.5.24) | n/a |
| Hook command missing | **Fails open: the command runs** | Fails open, unless the hook sets `"onFailure": "block"`, which blocks |

Two more findings from the same probes:

- **Gumbo's guards reach a dispatch only through a plugin the person installed.** `gumbo dispatch`
  passes neither engine a plugin or hook settings; the `no-verify` guard blocked a headless run here
  only because the Gumbo plugin was installed for the user.
- **A check can reach the person's GitHub credential on Windows despite its own home folder.** Git
  for Windows sets its credential manager in the system git config, outside the home folder, so
  `git credential fill` inside a check returned a github.com token. `GIT_CONFIG_NOSYSTEM=1` closes
  that path, but any process running as the person can still ask the credential manager directly;
  only OS-level isolation closes it.


See the dated test notes in [firstroux's concept](https://github.com/Noladev/firstroux/blob/main/docs/CONCEPT.md)
(section 6.4): `agy -p` runs headless from a script, returns schema-valid verdicts, enforces read-only
mode, and exposes remaining quota per model pool. Antigravity also recognizes Claude Code plugins:
`agy plugin validate` reports that `plugin install` converts them, so one plugin source may serve
both hosts.
