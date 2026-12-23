# How Gumbo stays within each vendor's terms

Gumbo runs on the coding-agent subscriptions you already pay for. This page says what the vendors'
terms allow, what Gumbo does to stay within them, and what it can't settle for you. It isn't legal
advice: the vendors' own pages are what count, and they change. Last checked against them on
2026-12-17.

## What the vendors allow

**Anthropic, for Claude Code.** You may sign in to the unmodified Claude Code with your own Claude
plan, and running it headless with `claude -p` on your plan draws from that plan's limits
([legal and compliance][cc-legal]; [Agent SDK with your plan][cc-sdk]). Plan credentials are only
for Anthropic's own apps: a third-party product may not offer Claude.ai login, route requests
through someone's plan credentials, or collect, store or intermediate their credentials or session
tokens ([legal and compliance][cc-legal]).

**Google, for the Antigravity CLI.** Running the unmodified CLI in headless mode, and calling it as
a tool or subagent from another harness, are permitted. Using its credentials outside the official
Antigravity runtime, and sharing, pooling or reselling one person's entitlements across several
people, are not. A violation may suspend your Antigravity access; Google says it doesn't affect
your wider Google account ([terms][ag-terms]; [FAQ][ag-faq]).

## What Gumbo does

- **It runs the official CLIs, unmodified, signed in as you.** Gumbo starts `claude` and `agy` as
  programs on your machine and configures them only through their documented flags and settings.
- **It never touches your credentials.** It doesn't read, store, relay or pool logins or tokens,
  and it offers no hosted service that runs agents on other people's logins.
- **It can't fall through to pay-per-token billing.** Gumbo removes AI API keys from the
  environment of every agent and check it starts, so a run uses your plan or doesn't run.
- **It is for one person's machine.** It doesn't run as shared CI on one person's login. For a
  token shared across repositories, Anthropic points to API keys instead, because a plan's token is
  tied to the person who made it ([GitHub Actions][cc-actions]); Gumbo doesn't use API keys.
- **Its work is bounded.** A run starts only from an issue a person approved; each agent run has a
  time limit; Gumbo waits on CI for at most two rounds; and `--min-remaining` stops a run before an
  allowance window runs low.

## What Gumbo can't settle for you

**How much is too much.** Anthropic's advertised limits "assume ordinary, individual usage of
Claude Code and the Agent SDK" ([legal and compliance][cc-legal]), a phrase it doesn't define, and
it added weekly limits in 2025 because some people ran Claude Code continuously in the background
([TechCrunch][tc-limits]). So keep runs few and one at a time, and look at what they use:
`gumbo budget` shows each allowance window, and `gumbo ledger` what runs cost, per engine and per
spec. Gumbo has no scheduled or overnight runs.

**What else applies to you.** Your employer's rules on AI tools and on where code may go apply on
top of the vendors' terms.

**Changes.** The vendors have changed these terms several times in 2026. If a vendor's terms stop
allowing something Gumbo does, Gumbo stops doing it.

## Sources

Each checked on 2026-12-17.

- [cc-legal]: Anthropic, Claude Code legal and compliance, https://code.claude.com/docs/en/legal-and-compliance
- [cc-sdk]: Anthropic, use the Claude Agent SDK with your Claude plan, https://support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan
- [cc-actions]: Anthropic, Claude Code GitHub Actions, https://code.claude.com/docs/en/github-actions
- [ag-terms]: Google, Antigravity terms, https://antigravity.google/terms
- [ag-faq]: Google, Antigravity FAQ, https://antigravity.google/docs/faq
- [tc-limits]: TechCrunch, 2025-07-28, https://techcrunch.com/2025/07/28/anthropic-unveils-new-rate-limits-to-curb-claude-code-power-users/

[cc-legal]: https://code.claude.com/docs/en/legal-and-compliance
[cc-sdk]: https://support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan
[cc-actions]: https://code.claude.com/docs/en/github-actions
[ag-terms]: https://antigravity.google/terms
[ag-faq]: https://antigravity.google/docs/faq
[tc-limits]: https://techcrunch.com/2025/07/28/anthropic-unveils-new-rate-limits-to-curb-claude-code-power-users/
