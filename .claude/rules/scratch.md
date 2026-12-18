# Scratch files

`.tmp/` holds temporary working notes (specs, plans, checklists). It is gitignored and may be
deleted at any time.

Never reference anything in `.tmp/` from tracked content. This covers:

- Source code and code comments (no "see PLAN.md", no "spec §16").
- Tests, test names and fixtures.
- README and other docs.
- Commit messages and pull request descriptions.

The same applies to internal planning labels such as milestone names (`m0`, `m1`, ...).

State the requirement or reason itself instead of pointing to where it was written down.
