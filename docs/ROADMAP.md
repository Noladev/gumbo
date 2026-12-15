# Roadmap

Gumbo is a light micro-factory for solo builders and small teams (1–10): people approve the work
and merge the result, and Gumbo runs the bounded build, the locked checks and a cross-family review
in between, on the subscriptions they already pay for. Since its dispatcher worked, Gumbo builds
itself: each change below goes spec, then an approved issue, then `gumbo intake`, and its pull
request carries the evidence. [Factory runs](RUNS.md), made by `gumbo history`, lists every dispatch that opened a pull
request, vetoes and failed CI included.

Ordering rule: **credibility first.** Do what makes a sceptical reader's checks come out true,
then what makes the factory's verdicts more trustworthy, then what fits it to a team's own process.

Status lives in GitHub: each line below links its issue, and each section is a milestone
([Now](https://github.com/Noladev/gumbo/milestone/1), [Next](https://github.com/Noladev/gumbo/milestone/2), [Then](https://github.com/Noladev/gumbo/milestone/3), [Later](https://github.com/Noladev/gumbo/milestone/4))
whose page shows what is open and done. A roadmap issue has no spec until someone writes one, and
intake builds an issue only once it has a `Spec:` line and a maintainer's `approved` label.

Every item works on both engines we hold today (Claude Code, Antigravity) and on macOS, Linux and
Windows. Other engines come later (see [ENGINES.md](ENGINES.md)).

## Now: ready to show

- **Done:** the honest README and runs page (#12, #16, #17, #18); the micro-factory positioning
  and what runs on your machine (#34, #38); checks with a home folder of their own and no
  credential variables (#35).
- **A dispatch's branches live until its pull request closes** (#40): `gumbo clean`, cleanup at
  the start of intake, and the factory's conventions written down.
- **Check lines with quotes on Windows.** Go escapes a check line's inner quotes in a way
  `cmd.exe` doesn't read, so `dir /b "C:\path"` or `go test -run "A|B"` fails under Gumbo while
  the same line works in `cmd` itself. Found while testing the separate check environment (#42).
- **A recording and prebuilt binaries**, so trying Gumbo doesn't need Go installed (#44, #43).
- **Contributor docs:** CONTRIBUTING and a code of conduct (#45), and a page on how Gumbo stays
  within each vendor's subscription terms (#46).

## Next: verdicts you can trust

- **Holdout tests** the author never sees, run against the build (#7, spec ruled).
- **Deterministic guards** that cost no allowance: new dependencies only where the spec allows
  them, and no newly skipped tests or suppressed lint (#47).
- **Human rescue rate:** whether a merged pull request is exactly what the dispatch produced, or
  needed a person's commits, shown by `gumbo history` from public data (#48).
- **Failed dispatches on the runs page**, including ones that fail before opening a pull request (#49).
- **A check wrapper.** Run each locked check through a sandbox the person already uses (Anthropic's
  sandbox runtime, `codex sandbox`, bubblewrap, Docker or Podman), as Bazel's `--run_under` and
  `go test -exec` do: a command template set per machine so a repository can't weaken it, exit
  codes passed through, a wrapper's own failure told apart from a failing check, and a refusal to
  run when a required wrapper fails. No agent's own sandbox covers the checks, because Gumbo runs
  them after the agent exits, so this is the layer that matters most (#50).
- **The author's runs of the checks, hardened too.** During its turn the author runs the check
  commands itself, in its own environment. Allowing it `gumbo checks --run` instead of the raw
  commands sends every run of the checks through the same separate environment, and later the
  same wrapper, on every platform (#51).
- **A guard on git hooks and config.** A linked worktree shares the main repository's hooks, and
  Gumbo's own commits run them, so check code that writes a hook would run again later. Fail the
  attempt when hooks or git config changed across it (#52).
- **Confirm the author's reads stay in the worktree.** Its file-reading tool isn't limited by path
  today; a harmless headless probe settles whether Claude Code confines it, and if not, scope it
  (#53).
- **`GOTOOLCHAIN=local` in checks**, so a check never downloads a Go toolchain (#54).
- **The agents' own sandboxes, turned on.** Claude Code's sandbox settings passed per run where the
  platform has it (macOS, Linux and WSL2; not native Windows), and Antigravity's `--sandbox`, with
  each run record saying what isolation was actually in force for the author, the judge and the
  checks, since a sandbox that can't start may do nothing silently. Antigravity already takes
  per-run settings from Gumbo, so its sandbox is likely a few more keys in that payload (#55).
- **`gumbo doctor`**, which probes whether a configured wrapper really blocks: writing outside the
  worktree, reading the home folder, opening a connection. Wrapper recipes for each runtime are a
  good first contribution, kept as documented examples rather than code in Gumbo (#56).

## Then: fit a team's own process

- **Judge options:** a committed list of files the judge never sees (#27); the verdict posted on
  the pull request (#29).
- **`gumbo setup`, the rest:** starter files (#28). Done: the ruleset (#24), the safe settings
  (#26), judging one task or milestone (#23) and rulings files (#25).
- **Amended spec text:** tell the judge which part of a spec a later section supersedes (#5).
- **Per-project settings:** branch names, the pull request template, the unit of work, paths that
  stop a run for a person, a step after the checks (such as a browser walk), and who marks a pull
  request ready, declared once per repository. Today's behaviour stays the default (#57).
- **`gumbo init`:** a project's checks, tasks command and agent instructions, scaffolded (#58).
- **Batches that stack:** issues of one batch built on each other in order, instead of all from
  the same commit (#59); intake retries on a transient forge error (#60).
- **A dispatch feed** for views such as the kitchen, a sibling project: `events.jsonl` from
  dispatch, `gumbo feed` locally and `gumbo history --json` from public pull requests (#77).

## Later

- **Built-in isolation for checks**, with no installs: a generated `sandbox-exec` profile on
  macOS, Landlock on Linux, and on Windows a restricted token that contains writes only (#61).
- **A container recipe**: the whole pipeline in a devcontainer with an egress firewall. Claude
  Code's subscription login works there; Antigravity's is unproven (#62).
- Risk tiers: docs and tests fast-track on clean evidence; auth, data, schema and CI changes need
  a person (#63).
- Several people dispatching against one repository; resuming after a crash or an empty allowance
  (#64).
- Opt-in local traces of a run: the rendered prompt, the patch, check output and the raw verdict
  (#65).
- The cheaper-model experiment (see M4 below) (#66).
- A third engine (Codex CLI), then open-weights and local models through an open harness (#67).
- Plain prompts through the engine adapters, for cross-family judging of model output (#6).
- Scheduled recipes within quota windows (entropy sweeps, doc gardening) (#68).
- Optional team sync of run records to MongoDB (#69).
- Graduating mature primitives to their own repos (#70).

## Writing

Each piece waits for the work it describes: why a coding agent's sandbox doesn't cover the tests a
factory runs after it (with the check wrapper); stopping agents from adding what nobody asked for
(with the first holdout catch); a field guide to running Claude Code and Antigravity headless (from
[ENGINES.md](ENGINES.md)); and the cheaper-model experiment's results.

## How we got here

Gumbo was built milestone by milestone, each ending with us using what it made. The milestones
and what each live run found are kept as they were written.

### M0. Mise en place (the kitchen setup)

Just enough harness to build everything else the same way, in both hosts.

- `AGENTS.md` as the instruction source in gumbo and firstroux; `CLAUDE.md` = `@AGENTS.md`.
- **Packaging build**: one source of skills, hooks, MCP and permissions → generated Claude Code
  and Antigravity plugin files. CI runs both validators and fails on drift.
- **Run-record schema v0**: the one shared format every primitive writes (who, what, engine, model,
  duration, budget snapshot before/after, result, verdicts).
- **Language: Go** (decided 2026-12-05) for the CLIs and hook adapters: one static binary per
  platform with no runtime to install, ~5 ms startup for hooks that fire on every tool call, and
  cross-compilation to every OS and architecture from one machine.

**Done when:** a trivial "hello" skill and hook install and behave the same in Claude Code and
Antigravity from one source.

**Status (2026-12-05):** built. `gumbo pack` generates one plugin folder that passes both
`claude plugin validate` and `agy plugin validate --strict`. The `gumbo-hello` skill and the
`no-verify` guard are verified live in **both** Claude Code 2.1.337 and Antigravity 1.5.24: the
skill answers, allowed commands still run, and `--no-verify` is blocked with Gumbo's reason.
**Open:** a full `plugin install` in both hosts (the live runs used `--plugin-dir` and workspace files).

### M1. Make the roux (spec work, for real)

The first thing we actually use.

- `specs/spec-format.md`: Roux's opinions on what a spec is, written as Roux's own first spec
  (the bootstrap).
- `roux check` levels 1-2: schema-valid headers, unique and well-formed requirement IDs, no
  dangling references, size caps, conventions referenced by ID.
- Skills: **roux-specify** (outline first, then write) and **roux-decide** (criteria and weights
  before scoring), packaged for both hosts.
- `roux check` runs as a hook and in CI.

**Done when:** we write real specs we need with Roux, from both Claude Code and Antigravity, and
they pass `roux check`. First targets: specs for one of our own (private) projects; those specs
live in that project's repo, and only the tooling and lessons land here.

**Status (2026-12-05):** mostly built. `roux check` (with `--trace`) and `roux packet` work; Roux's
format is two Roux specs (40 requirements, every one named by a test), checked in firstroux's CI.
The **roux-specify** and **roux-decide** skills ship as one plugin, packed by `gumbo pack`, valid in
both hosts. Both Claude Code and Antigravity used **roux-decide** headless to write a decision
that passes `roux check`, and the first real decision for a private project is scored and
awaiting its owner's ruling.

**Status (2026-12-07):** `roux check` runs as a hook. The Roux plugin ships Gumbo's
`check-after-edit` guard: in a project with a `roux.yaml`, every write or edit under `specs/` or
`decisions/` runs `roux check`, and the agent sees any problem with the edit's result. Verified
live in both hosts from the installed plugins. Gumbo's own specs (ledger, check hook, dispatcher)
were written with **roux-specify**. **Open:** conventions referenced by ID.

### M2. Taste it (lagniappe v0)

Cross-family review, applied first to specs, then to code.

- **Spec review**: request + draft spec → verdict (missing cases, scope creep, untestable
  requirements). Authored in one family, judged in the other.
- **Diff review**: spec + diff → approve or veto (*no lagniappe*).
- Schema-validated verdicts; an invalid or missing verdict is no verdict: never an approval, and
  not a veto. Every review writes a run record.

**Done when:** every spec PR in firstroux and gumbo carries a lagniappe verdict.

**Status (2026-12-05):** v0 built: `gumbo lagniappe --engine ID --spec FILE [--diff FILE | --base REF]`,
on the engine adapter (`gumbo engines`). Antigravity judged Roux's Claude-written format spec
across three rounds: round one found ten real problems (bundled requirements, an Intent that
didn't cover a feature, undefined header fields), which split the spec in two under its own size
cap. Round two showed that letting "an adjacent feature isn't listed" block made approval
unreachable, so verdicts now carry blocking **reasons** and non-blocking **notes**. Round three
approved both specs. **Open:** diff review on a real change; verdicts on PRs.

### M3. Count the cups (quota ledger v0)

- Read remaining budget from both engines (`agy usage`; Claude Code statusline `rate_limits`).
- Summarize run records: runs, verdicts, budget share per outcome.
- Guard: refuse to start a run when the window is below a threshold the user sets.
- **Cost per spec:** wall time and usage share per run, grouped by the spec file each run worked
  from. For agents these, not human hours, are what limit the work, so teams tune their spec size
  limits against what their agents actually finish in one run and one allowance window (see
  [Roux's sizing notes](https://github.com/Noladev/firstroux/blob/main/docs/SIZING.md)).
- **Later: optional team sync to MongoDB.** Run-record files stay the source of truth and Gumbo
  never needs a database to run. A team that wants one view across repos and people can sync
  run records to a MongoDB collection (they're already JSON documents with a published schema)
  and query the ledger there. The sync connects as a database user whose role can only insert
  and read, so the shared history can't be edited or deleted through it (verify this with a test
  before relying on it).

**Done when:** we can answer "what did last week's spec work cost us in quota, per engine?"

**Status (2026-12-07):** v0 built from [specs/gumbo-ledger.md](../specs/gumbo-ledger.md), the first
Gumbo spec written with Roux's `roux-specify` skill, approved by a cross-family lagniappe review,
ruled, then built with every requirement traced to a test. `gumbo budget` reads Antigravity's
pools and windows (`agy usage --json`); `--min-remaining` stops lagniappe from starting on a nearly
empty window; run records store the budget before and after; `gumbo ledger [--since]` totals runs,
time, tokens, statuses and allowance used per engine and per spec. `gumbo statusline`, set as
Claude Code's status line, saves the allowance windows Claude Code shows it, and `gumbo budget`
reports them with the time they were seen. Only interactive sessions feed it: headless `claude -p`
runs don't run the status line. **Open:** the optional MongoDB sync.

### M4. The line (dispatcher v0)

- Approved issue → fresh worktree → author run bounded by wall time and usage (either engine) →
  the project's own checks (for example `roux check`) → lagniappe → PR with evidence (spec link,
  checks, verdict, run record). The dispatcher takes the spec as a file in any format.
- Human-triggered only. Retry cap of 1, CI round cap of 2.
- **Locked checks.** The dispatcher records a hash of the check commands when a run starts, and
  rejects a result if they changed, so an agent can't redefine what "passing" means.
- **A receipt per task.** Every task the author completes gets its own run record, holding the
  results of its checks. The PR's evidence is the set of receipts, not the agent's word.

**Experiment: cheaper models for leaf tasks.** Plan and split the work with a strong model, then
build each small task with a cheaper one, with lagniappe and the locked checks as the quality gate.
For us the cost is subscription usage, not money per token, and plans meter models differently
(stronger models have tighter limits; Antigravity keeps separate pools per model family), so this
could stretch both subscriptions further. Measure it with the quota ledger (M3): usage, wall time,
rework and lagniappe vetoes per task, cheaper model against strong model on comparable tasks.
Adopt it only if the numbers hold.

Inspired by Ali Afshar's
[spex](https://virc.how/posts/slowing-down-to-speed-up-spex-formal-specs-and-cheaper-models/)
(2026), a private tool that plans with a strong model and runs single-commit leaf tasks on a cheap
one, each needing a passing test-and-lint receipt and a hash-locked command file. Its savings
figures come from a cost model with assumed inputs, not measured runs, hence an experiment
rather than a design choice.

**Done when:** a small approved issue in one of our repos becomes a reviewable PR without us
steering the agent.

**Status (2026-12-07):** v0 built from [specs/gumbo-dispatch.md](../specs/gumbo-dispatch.md).
`gumbo dispatch --spec FILE --author ID --judge ID` refuses to start without a `.gumbo/checks` list,
with the same engine on both sides, or below `--min-remaining`; otherwise it makes branch
`gumbo/<run id>` in a worktree under `.gumbo/worktrees/`, locks the checks by hash, runs the author
with exactly those commands allowed, commits, runs the checks itself, has the other engine review
the diff, retries once with what went wrong, and writes `evidence.md` and a run record (the
receipt) per attempt. Dry run: Claude Code built a small spec in a scratch repo in one attempt and
Antigravity approved it. That run found a Windows bug: the `claude` command resolved to npm's
`claude.cmd` shim, and cmd.exe ends a batch file's command line at the first newline, so a
multi-line prompt silently lost `--output-format json`. Engines now prefer a real `.exe` on PATH
and refuse multi-line arguments to a shim. With `--pr` (SPEC-gumbo-dispatch-pr), a ready dispatch
pushes its own branch, opens a draft pull request with the evidence as its description, waits for
CI, sends failing jobs' logs back to the author for at most two CI rounds, and marks the pull
request ready only when CI passes; it never merges. Tested against a local bare remote and a fake
`gh`, then run live on this repository: Claude Code built SPEC-gumbo-checks in one attempt,
Antigravity approved it, all nine CI jobs passed, and the pull request was marked ready, with no
person in the loop. The live run found two things. A ruled spec can't land on main before its
code, because `roux check --trace` fails on untested requirements, so the spec went on its own
branch and the pull request went into that branch. And the evidence named the worktree by its
absolute local path, which a public pull request must not carry; it is now relative.
**Tasks and intake (2026-12-07).** A Roux spec may end with a `Tasks` section, one line per thin
slice, each covering requirements ([SPEC-roux-tasks][roux-tasks]). Requirements of unfinished tasks
don't need tests yet, so a spec with tasks lands on main before its code, which removes the
workaround PR #1 needed. With `.gumbo/tasks` naming `roux tasks`, the dispatcher builds a spec task
by task, each a full attempt with its own checks, a review scoped to the task's change, and one
retry, and confirms each task reports done (SPEC-gumbo-dispatch-tasks). `gumbo intake` takes the
oldest open issue labelled `approved` by someone with write access, dispatches the spec its
`Spec:` line names with `--pr`, and reports back on the issue with a comment and `gumbo:` labels
(SPEC-gumbo-intake). First live run (2026-12-08): the owner approved an issue naming
SPEC-gumbo-ci-ignore, and `gumbo intake` took it, built both of its tasks in one attempt each
(Claude Code authoring, Antigravity reviewing), opened a pull request that closes the issue, saw all
nine CI jobs pass, marked it ready, and labelled and commented on the issue. It found one race: a
review bot (CodeRabbit) registered its check after every other check had passed, so Gumbo called CI
passed without it; a pass now waits out the two-minute grace period (REQ-DPR-015). Roux's trace
now skips hidden folders, so dispatch worktrees under `.gumbo/` don't break a checkout's own trace.
Second live run (2026-12-08), two issues: #3 became a ready pull request after one CI round; #4
stayed a draft. Both first pushes failed CI on formatting, which CI checks only on Linux and macOS
and the locked checks didn't check at all; a gofmt test in `go test` now closes that gap. #4's CI
round then failed because the judge was denied a command it asked for, the very bug #3 fixes
(recorded as a veto with no verdict); why the judge wants commands is open as #12.
Third live run (2026-12-14), four issues in one intake batch: #12, #16 and #18 each became a ready
pull request on its first attempt and first CI push. #17 failed: its spec put tests for its wording
requirements out of scope, while the trace rule needs a test for every requirement; the author
tested them and the judge rightly vetoed. With the line removed it built cleanly. #16 fixed the
allowance capture of #11, whose spec had no sample of the event and guessed its shape wrong.
Lessons: a spec for an undocumented format carries a real, sanitized sample, and a spec review
should know the trace rule. Intake doesn't retry a transient forge error (one 502 stopped a run),
and every issue in a batch is built from the same commit, so issues that touch the same files
conflict until the first is merged. `gumbo history` lists only dispatches that opened a pull
request, so one that fails before then is missing from the page.
**Open:** crash recovery and running several dispatches; stacking a batch's dispatches; intake
retries; failed dispatches on the runs page; the cheaper-model experiment.

[roux-tasks]: https://github.com/Noladev/firstroux/blob/main/specs/roux-tasks.md
