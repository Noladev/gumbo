# What a software factory is expected to do, and what a micro-factory like Gumbo does on subscriptions

This is Gumbo's coverage map: every capability people reasonably expect from a software factory,
whether it ports to subscription-powered agents, and which primitive owns it. It's the checklist we
hold ourselves to before calling Gumbo ready for the work people trust it with.

**Port** column:
- **Yes**: works on subscriptions with no meaningful compromise.
- **Shaped**: works, but the subscription model changes the design (noted).
- **No**: not feasible or not allowed on consumer subscriptions; we say so rather than fake it.

## 1. Intake and planning

| Capability | What it means | Port | Gumbo |
|---|---|---|---|
| Work ledger | One durable list of work with status and dependencies | Yes | GitHub Issues + labels (no new infra) |
| Signal intake | Issues, CI failures, scanner findings and alerts become draft work items | Shaped: drafts only; a human approves before any agent runs | dispatcher (intake adapters) |
| Spec drafting | Turn a request into a checkable spec | Yes | Roux |
| Spec gate | Human approval before implementation | Yes | `approved` label, set only by maintainers |
| Decomposition | Split a spec into independently runnable tasks | Yes | Roux (task list in the packet, size-capped) |
| Triage and priority | Decide what runs next within the quota available | Shaped: priority is "what fits in this window" | dispatcher + quota ledger |

## 2. Harness and context

| Capability | What it means | Port | Gumbo |
|---|---|---|---|
| Agent instruction map | A short, shared map of build/test commands and rules | Yes | harness kit (`AGENTS.md` + `CLAUDE.md` import) |
| Skills | Task-specific know-how loaded on demand | Yes | harness kit (Agent Skills spec, synced for both engines) |
| Convention enforcement | Approved stack and architecture rules enforced by lint | Yes | Roux (conventions → allowlist + rules) |
| Remediation-injecting linters | Lint errors that tell the agent how to fix them | Yes | harness kit |
| Anti-reward-hacking hooks | Block `skip`, lint overrides, edits to generated files and `.env` | Yes | harness kit (hooks for both engines) |
| Reproducible setup | One script that boots a fresh worktree to a testable state fast | Yes | harness kit (`setup` contract) |

## 3. Execution

| Capability | What it means | Port | Gumbo |
|---|---|---|---|
| Isolation | Each run in its own worktree or sandbox | Yes: worktrees locally; Claude cloud sessions and Antigravity Remote Agents are sandboxes included in the plan | dispatcher |
| Bounded runs | Turn caps, timeouts, retry caps | Yes | dispatcher (hard caps; default 1 retry) |
| Model routing | Hard work to the strongest model, routine work to cheaper ones | Shaped: routing across *plans and quota pools*, not price lists | dispatcher + quota ledger |
| Concurrency | Several runs at once | Shaped: low, bounded concurrency per person; no 24/7 swarms ("ordinary individual use") | dispatcher |
| Crash recovery | A failed run resumes or restarts cleanly | Yes | dispatcher (state in the issue + run record; idempotent steps) |
| Credential isolation | Secrets never enter the agent's environment | Yes, with care | dispatcher (git push and API calls are deterministic steps outside the agent) |
| Network egress control | Default-deny outbound traffic | Shaped: available in containers and sandbox modes, not in a plain local session | harness kit (opt-in sandbox profile) |
| Unattended scheduling | Nightly and periodic runs | Shaped: Claude cloud scheduled tasks (min 1 h) and Antigravity's own scheduler; within quota | dispatcher |

## 4. Verification

| Capability | What it means | Port | Gumbo |
|---|---|---|---|
| Deterministic checks | Lint, types, tests, build inside the loop | Yes (zero quota) | harness kit + project CI |
| CI feedback loop | CI failures go back to the authoring agent, not a human's inbox | Yes, capped | dispatcher (max 2 CI rounds) |
| Spec traceability | Every requirement has a test; every tagged test has a requirement | Yes | Roux (`roux check`) |
| Cross-family judge | A different model family vetoes scope creep and spec mismatches | Yes, and it spreads quota load | lagniappe |
| Holdout tests | Scenarios the agent can't read, run against the build | Yes (local/CI execution, no model needed) | holdout runner |
| Security scanning | Secrets, SAST, dependency vulnerabilities | Yes (free OSS scanners) | harness kit (gitleaks, semgrep, osv-scanner wiring) |
| Runtime sensors | Browser, logs and metrics the agent can inspect | Yes for local dev; heavy for complex systems | harness kit (opt-in, per project) |
| Output validation | Never trust an agent's "success"; validate every structured result | Yes | all primitives (schema-validated; invalid = fail) |

## 5. Review and merge

| Capability | What it means | Port | Gumbo |
|---|---|---|---|
| Evidence PRs | The PR carries spec link, checks, judge verdict, run record | Yes | dispatcher |
| Risk tiers | Autonomy by blast radius: fast-track docs/tests, human sign-off on auth/data/schema/CI | Yes | dispatcher + GitHub rulesets/CODEOWNERS |
| Merge queue | Serialized landing, conflict handling | Yes (GitHub merge queue or rebase-on-land) | dispatcher |
| Comprehension aids | Short "why" summaries and decision records so humans keep the mental model | Yes | Roux (decisions) + dispatcher (PR summary) |

## 6. Deploy and operate

| Capability | What it means | Port | Gumbo |
|---|---|---|---|
| Deploy | Ship merged changes | Out of scope: use the project's existing CI/CD | n/a |
| Production signals back to intake | Errors and alerts become draft work | Shaped: drafts only, human approval to run | dispatcher (intake adapters) |

## 7. Governance and telemetry

| Capability | What it means | Port | Gumbo |
|---|---|---|---|
| Run records / audit trail | Who asked, what ran, which engine and model, verdicts, outcome | Yes | shared run-record schema (every primitive) |
| Cost metering | Spend per durable change | Shaped: measured in **quota-window share**, not dollars | quota ledger |
| Factory metrics | Time to signal, judge veto rate, holdout escape rate, 14-day rework, cost per durable outcome | Yes | quota ledger (reads run records); see [Factory metrics](#factory-metrics) |
| Supply chain | SHA-pinned CI actions, scanned skills/plugins/MCP configs | Yes | harness kit |
| Identity | Agent work is attributable and distinguishable from human work | Shaped: on consumer plans runs act **as the person**; we mark agent work with commit trailers, labels and run IDs instead of a bot account | dispatcher |
| Policy as code | The rules above live in versioned config, not tribal knowledge | Yes | harness kit + Roux conventions |

### Factory metrics

These five are metrics Gumbo chose to judge its own factory by. They are not an industry standard,
and other factories measure different things. What `gumbo ledger` reports today:

| Metric | Reported by `gumbo ledger` today |
|---|---|
| Time to signal | No |
| Judge veto rate | Partly: it counts runs by outcome, `vetoed` among them, per engine and per spec, but doesn't compute the rate |
| Holdout escape rate | No: holdout tests aren't built |
| 14-day rework | No |
| Cost per durable outcome | Partly: it totals allowance used, wall time and tokens per engine and per spec, but doesn't yet tell durable outcomes from reworked ones |

## 8. Continuous maintenance

| Capability | What it means | Port | Gumbo |
|---|---|---|---|
| Entropy sweeps | Scheduled small cleanup PRs (dead code, duplicate helpers) | Shaped: off-peak, quota-budgeted | dispatcher (scheduled recipes) |
| Doc gardening | Keep docs and the instruction map current | Shaped: same | dispatcher (scheduled recipes) |
| Dependency updates | Bumps with verification | Yes (Renovate/Dependabot open them; Gumbo only fixes breakages) | dispatcher |

## 9. Team

| Capability | What it means | Port | Gumbo |
|---|---|---|---|
| Shared ledger and handoffs | Anyone can pick up anyone's work with full context | Yes | GitHub Issues + spec packets + run records |
| Per-person engines and quota | Each person's agents run on that person's plan | Yes, and required by the terms | dispatcher (runs under the operator's own login) |
| Team CI on a personal token | Repo events triggering agents on one member's subscription | **Avoid**: a token is tied to the person who made it, so it would spend their plan on others' work. Use it only for that person's own approved issues, or run on the operator's machine | dispatcher (documented constraint) |

## Things we deliberately don't promise

- **24/7 high-concurrency swarms.** Subscription limits and "ordinary individual use" terms rule
  them out. Gumbo is a factory that runs in your windows, not around the clock.
- **Bot identities and service accounts** on consumer plans. Available on business plans; not assumed.
- **Lights-out "dark factory" autonomy.** A human approves every spec and signs off on high-risk
  merges. That's a design choice, not a limitation we're hiding.
- **Microsecond-cheap retries.** Every retry costs quota, so Gumbo caps them and measures them.
