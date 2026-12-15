# Gumbo's conventions

The rules of the factory in one place: how Gumbo names what it makes, how work gets approved, how
it reports back, and what it leaves alone. Each one is something the code does today.

## Branches

- **Every dispatch works on a `gumbo/` branch.** `gumbo dispatch` makes a branch named
  `gumbo/<run id>` in a worktree under `.gumbo/worktrees`, and pushes that branch when it opens a
  pull request. Gumbo makes no other branches, and never touches a branch whose name doesn't start
  with `gumbo/`.
- **A dispatch's branches live until its pull request is merged or closed.** The worktree, the
  local branch and the pushed branch stay while the pull request is open, so a person can look at
  them. Once it is merged or closed, `gumbo clean` lists them and `gumbo clean --apply` removes
  them; `gumbo intake` does the same before it takes an issue. Only branches a run record names as
  a dispatch's branch are removed. A dispatch that never opened a pull request, or whose worktree
  has uncommitted changes or untracked files, is kept for a person to inspect.

## Approving work

- **An issue names its spec on a `Spec:` line.** The issue's body carries a line
  `Spec: specs/<name>.md` naming a spec committed on the default branch. `gumbo intake` builds that
  spec and nothing else; an issue without one is labelled `gumbo:failed` with a comment saying what
  to add.
- **The `approved` label starts the work, and only someone with write access may add it.**
  `gumbo intake` takes the oldest open issue labelled `approved` (or the label `--label` names). It
  checks who added the label, and skips the issue unless that account has write, maintain or admin
  permission on the repository.

## Reporting back

- **`gumbo:` labels say where an issue stands.** `gumbo intake` sets them, and any label starting
  `gumbo:` marks an issue it has already taken:
  - `gumbo:building`: Gumbo is building this issue's spec.
  - `gumbo:review`: Gumbo opened a pull request that's ready for review.
  - `gumbo:failed`: Gumbo couldn't finish this issue; its comment says why.

  Remove `gumbo:failed` or `gumbo:review` to let intake take the issue again.
- **Gumbo never merges.** It opens a pull request with the evidence, and marks it ready when CI
  passes. A person reviews and merges it, or closes it.

## What stays on your machine

- **Run records stay on the person's machine.** Every run writes a record to `.gumbo/runs/`, which
  is git-ignored because records hold usage numbers. Gumbo never commits or pushes them, and
  `gumbo clean` never removes them. `gumbo history` builds its public page from the forge alone.
