# Commit rules

Conventional Commits, lightly customized.

## Format

```
<type>(<scope>): <imperative summary in <=72 chars>

Optional body explaining WHY. Wrap at 100.
```

## Types

`feat`, `fix`, `refactor`, `perf`, `style`, `chore`, `docs`, `test`, `build`, `ci`.

## Scope

Package or top-level area: `cli`, `store`, `chat`, `render`, `terminal`,
`instructions`, `deps`, `ci`, `docs`, `repo` (root config such as `mise.toml`,
`.gitignore`), `claude` (`.claude/`), etc. Match the directory the change
primarily touches.

Never use internal planning labels (milestones such as `m0`, `m2`) as scope or
anywhere in the message; they mean nothing outside the plan.

## Body

- Explain the **why**. The diff already shows the *what*.
- Wrap lines at 100 characters.
- Optional — small, obvious changes don't need one.

## Breaking changes

Append `!` after scope and add a `BREAKING CHANGE:` footer.

```
refactor(store)!: rename messages.sender to messages.author

BREAKING CHANGE: Existing databases require migration; see
internal/store/migrate.go step 2.
```

## Examples

```
feat(cli): accept global flags after the subcommand
fix(render): escape C1 control characters in plain output
chore(deps): bump modernc.org/sqlite to 1.34.0
```

## Rules

- Summary is **imperative mood** ("add", not "added" / "adds").
- Summary is ≤72 characters. No trailing period.
- No emoji in the subject line.
- Do not batch unrelated changes in one commit. A dependency bump goes in its
  own `chore(deps): ...` commit so the diff is reviewable.
- Never `git commit --no-verify` to skip hooks. If a hook fails, fix the
  underlying issue.
- Never amend a pushed commit. Create a new commit instead.
