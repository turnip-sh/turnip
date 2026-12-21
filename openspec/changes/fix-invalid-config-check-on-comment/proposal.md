# Proposal

## Why

An invalid `turnip.yaml` fails the `turnip` check when the automatic
plan finds it, but not when a comment trigger does. The comment path
posts the reply and leaves the check as it was, so the same broken file
leaves branch protection's required check in two different states,
depending on how turnip was asked.

The usual way to hit it is a draft pull request. The automatic plan
skips drafts, so a `/turnip diff` comment is the only read of the
configuration, and a required `turnip` check stays "Expected" with the
reason only in the reply. Server settings can also change between the
automatic plan and a comment. A file that a newly deployed setting no
longer permits is then invalid on the comment path alone, and the
check still shows what the automatic plan found. `docs/using/
troubleshooting.md` already says every invalid configuration fails the
check, which is true today only on the automatic path.

## What Changes

- **A comment that finds `turnip.yaml` invalid marks the head commit's
  record as having an invalid configuration**, and publishes the
  `turnip` check, as the automatic path does. The check fails with the
  title `invalid turnip.yaml` and the summary it has today. The reply is
  unchanged. The mark outranks every Outcome, as it does today, so a
  comment that finds an already applied commit's file invalid (a Server
  setting changed since) turns its green check red: the file cannot be
  used by this Server, and merging it would break the next pull
  request's plan.
- **The rule is unchanged where the comment never reads the file:** a
  comment whose commands are all `unlock`, and a comment refused before
  the read (a closed pull request, a fork).
- **A missing `turnip.yaml` is still not marked on either path:** the
  automatic path stays silent, and the comment path keeps its reply.
- **A comment that cannot fetch `turnip.yaml` leaves the check as it
  was** (decided 2026-12-18). An invalid file is a fact about the
  commit. A failed fetch is a fact about the moment: an authentication,
  permission or rate-limit problem with turnip's GitHub App, which the
  reply reports and another comment retries. The automatic path still
  marks a failed fetch, since without it a required check would wait
  forever with no plan behind it.
- **A read that finds the configuration valid clears an earlier mark on
  that commit**, on either path, and the check is published again
  (decided 2026-12-18). Today nothing clears the mark, and the verdict
  reads it before any Outcome. So a transient fetch failure on the
  automatic plan keeps the commit's check failed even after a later
  plan succeeds, and so does a file a Server setting refused and a
  later setting permits. The check follows the latest read of the
  configuration at that commit.
- **A cleared record that holds no Project yet shows `no projects
  planned yet`**, in progress, with the summary `No project has been
  planned on this commit yet.` (found writing the specs, 2026-12-21).
  It is what a check shows between the clearing and the plan's result
  when the mark came from a failed fetch, since nothing was planned.
  Without the row the verdict's last row would title it `0/0 projects
  up to date`, a title no check shows today.

## What you'll see

A draft pull request carries an invalid `turnip.yaml`, and a
collaborator comments `/turnip diff`:

| | Reply | `turnip` check |
|---|---|---|
| Today | `The turnip configuration is invalid, so no operations ran.` with every reported problem | not created, so GitHub shows a required `turnip` as "Expected" |
| After | unchanged | failure, titled `invalid turnip.yaml`, with the summary `The turnip configuration on this commit is invalid, so nothing could be planned. The pull request comment has the details.` |

The automatic plan's fetch of `turnip.yaml` failed (a GitHub rate limit), so the check failed as
`invalid turnip.yaml`. A later `/turnip diff` on the same commit reads
the file and plans it:

| | `turnip` check |
|---|---|
| Today | still failed, `invalid turnip.yaml`, until the next push, whatever the plan finds |
| After | in progress, `no projects planned yet`, while the plan runs; then the plan's Outcome, for example in progress, `0/1 projects up to date`, when it finds changes |

## Not in this change

- A failed fetch on the automatic path is still titled `invalid
  turnip.yaml`, though the file may be fine: not planned. A later read
  that finds the file valid now clears the mark instead.
- The comment path's replies for a missing, invalid or unreadable
  configuration: unchanged.
- The "nothing affected" mark (`no projects affected`), which only the
  automatic plan's match sets: unchanged.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `merge-check`:
  - "Whole-commit facts from the automatic plan", renamed "Whole-commit
    facts": a comment that finds the configuration invalid marks the
    head's record too, a read on either path that finds it valid clears
    the mark, and the scenario that states today's gap is reversed;
  - "The verdict": the `no projects planned yet` row.
- `configuration`: "Replies for a missing, invalid or unreadable
  configuration". The comment path marks an invalid configuration for
  the `turnip` check, as the automatic path does, and leaves the check
  as it was when the fetch fails. The known-issue note goes.

## Impact

- `internal/orchestrator`:
  - `comment.go`: where the comment path's configuration read fails,
    mark and publish the head's record for an invalid file, through
    the helper the automatic path uses;
  - `prstatus.go`: a way to clear the mark, used by every read that
    finds the configuration valid;
  - `verdict.go`: the `no projects planned yet` row;
  - tests for the draft case, a failed fetch on the comment path, the
    unread cases (all `unlock`, closed, fork), a missing file, and a
    valid read clearing a mark on each path.
- `docs/using/troubleshooting.md` and `docs/using/pull-requests.md`
  already describe an invalid configuration failing the check on either
  path. They gain the draft case, that a later valid read clears the
  mark, and the `no projects planned yet` row of the check's states.

## Dependencies

- Builds on the `turnip` check's record and verdict (`merge-check`), and
  on `unlock` never reading the configuration (`commands`).
- Overlaps no open change's spec delta.
- **`operation-scheduling` depends on this** (its "Depends on" column
  names it). It reports an invalid dependency graph as any invalid
  `turnip.yaml` is reported, which on the comment path fails the
  `turnip` check only once this lands.
