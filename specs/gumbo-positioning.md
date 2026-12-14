---
id: SPEC-gumbo-positioning
title: Say what Gumbo is, for whom, and what it runs as
status: ruled
owner: Noladev
date: 2026-12-14
decisions: []
---

# Say what Gumbo is, for whom, and what it runs as

## Intent

Gumbo's README speaks to teams of two to ten, but its first users build alone, and solo builders
feel the review bottleneck hardest. "Software factory" also makes some readers picture unattended
"dark" factories and enterprise platforms. The owner ruled the new positioning (2026-12-14): a
governed micro-factory for solo builders and small teams of one to ten, light rather than dark,
with people at the two gates that matter. The plugin's description and `docs/CAPABILITIES.md`
still say "production-grade", because the claims spec covered only the README; both lose it, and a
test keeps the plugin's description in step with the README. And because
a reader who checks security first should find the risk stated before they find it themselves,
the README says plainly what runs on their machine and as whom.

## Not in scope

- Rewording the rest of the README, or other documents beyond those named here.
- Building any isolation; the README only describes it as planned.
- A security policy with a contact address, which is the owner's to write.

## Requirements

- **REQ-POS-001**: The README's tagline, its first bold line, shall read "A governed software micro-factory for solo builders and small teams (1–10), built on the coding-agent subscriptions you already pay for."
- **REQ-POS-002**: The README's first paragraph shall ask "what does a right-sized micro-factory look like for one builder or a team of up to ten, running on the subscriptions they already have?" in place of its question about a team of two to ten.
- **REQ-POS-003**: The README shall follow its first paragraph with this paragraph: "Gumbo is a light factory, not a dark one. People stay at the two gates that matter: approving the work and merging the result. Between them, Gumbo automates a bounded build, locked checks and a review by a different model family, within the plan allowances you already pay for."
- **REQ-POS-004**: The plugin's source manifest, `plugin/plugin.json`, shall give as its description `Gumbo: ` followed by the README's tagline with its first letter in lower case.
- **REQ-POS-005**: The repository's tests shall fail if the plugin's source manifest description and the README's tagline differ as REQ-POS-004 describes.
- **REQ-POS-006**: The `docs/CAPABILITIES.md` file shall not contain the phrase `production-grade`, in any letter case.
- **REQ-POS-007**: The README shall have a section titled `What runs on your machine` saying that the author and the checks run as the person's own operating-system account, and that checks run code the author wrote, with that account's access to its files and the network.
- **REQ-POS-008**: The `What runs on your machine` section shall name what narrows that risk today: only approved work starts a run, the author can't run commands other than the locked checks, AI API keys are removed from the author's and the checks' environment, and the judge can't change files.
- **REQ-POS-009**: The `What runs on your machine` section shall say that running the checks in a separate environment, and stronger isolation, are planned, and link to `docs/ROADMAP.md`.

## Scenarios

### SCN-001: A reader lands on the README

Covers: REQ-POS-001, REQ-POS-002, REQ-POS-003

Given the README
When a reader reads its opening
Then they see the micro-factory tagline for one to ten builders, the question about one builder or a team of up to ten, and the light-factory paragraph

### SCN-002: The plugin says the same

Covers: REQ-POS-004, REQ-POS-005, REQ-POS-006

Given `plugin/plugin.json`, the README and `docs/CAPABILITIES.md`
When the tests run
Then the description is `Gumbo: a governed software micro-factory…` matching the tagline, a changed tagline without a changed description fails them, and CAPABILITIES has no `production-grade`

### SCN-003: A reader checks the risk first

Covers: REQ-POS-007, REQ-POS-008, REQ-POS-009

Given the README
When a reader looks for what Gumbo runs and as whom
Then `What runs on your machine` says the author and checks run as their account with its file and network access, lists the four things that narrow it, and says separate check environments and isolation are planned, linking to the roadmap

## Tasks

- [ ] **TASK-1**: Rewrite the README's opening and tagline, match the plugin description to it with a test, and reword CAPABILITIES. Covers: REQ-POS-001, REQ-POS-002, REQ-POS-003, REQ-POS-004, REQ-POS-005, REQ-POS-006
- [ ] **TASK-2**: Add the `What runs on your machine` section. Covers: REQ-POS-007, REQ-POS-008, REQ-POS-009

## Ruling

Ruled 2026-12-14 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves; Antigravity approved this text. The owner ruled the
positioning and put this work in the roadmap's Now the same day.
