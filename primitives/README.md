# Primitives: incubation and graduation

Each primitive starts life in `primitives/<name>/` and graduates to its own repo when it's ready.
Incubating together keeps shared schemas and CI in one place while the contracts are still moving.

## Every primitive has

- **A CLI** that does the job with no model calls where possible.
- **An Agent Skills skill** (`SKILL.md`, spec-compliant frontmatter only) so Claude Code and
  Antigravity can drive it.
- **A README for strangers**: what it does alone, in one paragraph, before any mention of Gumbo.
- **A run record** for every invocation that does real work, in the shared format
  (`schemas/run-record`, to be designed first).
- **No dependency on another primitive's code.** Only on published schemas.

## Graduation

A primitive moves to its own repo when all of these are true:

1. **Someone uses it alone.** It has solved a real problem in a real project without the rest of
   Gumbo.
2. **Its contracts are stable.** The JSON schemas it reads and writes haven't changed shape in
   recent use.
3. **It stands on its own.** Its own tests, its own docs, its own release.

Graduation keeps history (`git subtree split` or `git filter-repo`), and this repo keeps a pointer.
Roux skipped incubation: it started as its own repo, [firstroux](https://github.com/Noladev/firstroux).
