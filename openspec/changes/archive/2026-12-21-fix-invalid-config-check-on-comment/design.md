# Design

## Context

Each pull request's head commit has one record in Redis (a hash under
`prStatusKey`), from which `verdictFor` computes the `turnip` check and
`publishAggregate` publishes it. An invalid configuration is the field
`m:config` set to `invalid`; it is the verdict's first row, so it
outranks every Outcome.

| | Automatic path (`handlePlanTrigger`) | Comment path (`HandleIssueComment`) |
|---|---|---|
| Before the read | draft skipped | collaborator check, fork refusal, closed refusal; no read when every command is `unlock` |
| The read | `fetchConfig` at the event's head commit | `fetchConfig` at the head commit `GetPullRequest` returned |
| A failed read | marks `m:config` and publishes (`markAutomaticVerdict`), then comments | sets the reply text only |
| A valid read | marks nothing affected, or starts the plans | resolves the commands |

Nothing deletes `m:config`: a mark lasts until the record expires, 90
days after its last write.

A third read exists: a mutating command whose plan ran at an older
commit reads the configuration there (`commandScope.configAt`), and a
failure refuses that command's Project in the results comment. That
commit is no longer the head, so its check gates nothing, and this
change leaves that read as it is (found in review, 2026-12-21).

How a read failed is decided in one place today, `configErrorComment`,
which picks the reply:

| `fetchConfig` returned | Kind | Reply |
|---|---|---|
| `ErrConfigMissing` | missing | the missing-configuration warning |
| `*config.ParseError` or `config.ValidationErrors` | invalid | the invalid-configuration warning |
| anything else | fetch failed | the caution comment |

`config.Parse` resolves every `uses:` against the Server's catalog (the
image aliases and `TURNIP_ALLOWED_IMAGES`), so an image the Server does
not allow is a validation error: a Server setting can make one file
invalid and later valid again, at the same commit.

Only a collaborator's comment, on an open pull request from the
repository itself, reaches the comment path's read. Marking from a
comment therefore gives no one a new way to touch the check.

## Goals / Non-Goals

**Goals:**

- Every read of the configuration is classified once, the same way on
  both paths, and that one classification picks both the reply and
  what happens to the record.
- The comment path marks an invalid file on the head commit's record
  and publishes it.
- A valid read on either path clears a mark and publishes the check
  again. On an unmarked commit it writes nothing and calls GitHub for
  nothing.
- The verdict's `no projects planned yet` row.

**Non-Goals:**

- A comment's reply, and whether a failure to publish a mark is said in
  it: the reply is unchanged, and the failure is logged, as it is for
  the automatic path's marks today.
- The nothing-affected mark, which only the automatic plan's match
  sets.
- A separate title for the automatic path's failed fetch.
- The read a mutating command makes at its plan's commit: it marks and
  clears nothing.

## Decisions

### 1. One classification of a read, used by the reply and the record

A small unexported type names the four kinds: valid, missing, invalid
and fetch failed. One function maps `fetchConfig`'s error to it, using
the tests `configErrorComment` makes today, and `configErrorComment`
switches on that kind instead of testing the errors itself.

**Alternative considered:** test `errors.As` at each new site, as
`configErrorComment` does.
**Rejected because:** three places (the reply, the automatic path's
mark and the comment path's mark) would each restate which errors are
invalid. A new error type in `internal/config` would then fix the reply
and not the check, or the reverse, which is this bug's shape again.

### 2. What each kind does to the record, per path

| Kind | Automatic path | Comment path |
|---|---|---|
| valid | clear a mark | clear a mark |
| invalid | mark | mark |
| fetch failed | mark | nothing |
| missing | nothing | nothing |

Both paths call one method on the Orchestrator with the read's kind and
the path. It writes the fact and publishes it: the helper that marks
and publishes today (`markAutomaticVerdict`) is renamed for what it now
does, since the comment path uses it too. The nothing-affected mark
keeps using it as before.

The comment path applies it right after `fetchConfig`, before the
command loop, at the head commit `GetPullRequest` returned: the same
commit the read used, and the one a plan from this comment records its
Outcome on. The automatic path applies it right after its own
`fetchConfig`, before it marks nothing affected or starts the plans.
On either path the fact is written and published before the reply or
comment is posted, which is the automatic path's order today.

```mermaid
flowchart TD
    R[fetchConfig] --> K{kind}
    K -->|valid| C[clear the mark if set]
    K -->|invalid| M[mark and publish]
    K -->|fetch failed| P{path}
    K -->|missing| N[nothing]
    P -->|automatic| M
    P -->|comment| N
    C -->|was set| Pub[publish]
    C -->|was not set| N
    M --> Next[reply or comment, then commands or plans as today]
    Pub --> Next
    N --> Next
```

**Alternative considered:** fold the clearing into the next write the
read leads to (the nothing-affected mark, or each plan's Outcome).
**Rejected because:** a valid read can lead to no write at all (a
comment whose selector matches nothing), and the check would then keep
reading `invalid turnip.yaml` after a read found the file valid. A
plan's Outcome also lands minutes after the read, so the check would
stay red while the plan runs.

### 3. Clearing is one conditional, atomic write

The record store gains a method that clears the mark only when it is
set, and reports whether it did:

```go
func (s *recordStore) ClearConfigInvalid(ctx context.Context, ref prRef) (cleared bool, err error)
```

It runs one short script, so the field's deletion, the version bump and
the expiry refresh happen together or not at all:

```lua
-- KEYS[1]: the record; ARGV[1]: the record's TTL in seconds
if redis.call('HDEL', KEYS[1], 'm:config') == 0 then return 0 end
redis.call('HINCRBY', KEYS[1], 'm:version', 1)
redis.call('EXPIRE', KEYS[1], ARGV[1])
return 1
```

The caller publishes only when `cleared` is true. On an unmarked commit
the script deletes nothing, bumps nothing and creates no key, and
nothing is sent to GitHub. A failure running it is logged, and the read
goes on as valid: the plans or commands it leads to run.

**Alternative considered:** read the record first (`ReadPRStatus`), and
delete the field with the existing pipelined write when it is marked.
**Rejected because:** that is two round trips on every valid read, the
commonest read there is (every push and every comment in every
repository that has a configuration), with a window between them. The
script costs one round trip and decides atomically.

**Alternative considered:** delete the field and bump the version
unconditionally in the existing pipeline, and publish when the
deletion removed something.
**Rejected because:** `m:version` is bumped by every write that changes
the verdict and only by those. An unconditional bump on every valid
read makes a concurrent publisher on another replica see a change that
is not one, and publish again.

### 4. The `no projects planned yet` row

`verdictFor` gains a row after nothing affected and before the refusals:
no Project in the record gives in progress, with the title from a new
helper beside `noProjectsAffectedTitle` and the summary `No project has
been planned on this commit yet.`. `shouldPublish` is unchanged: an
empty record is published only when a check already exists, which, for
a record with no Project and no mark, happens only after a clear.

**Alternative considered:** no new row, leaving the last row's
`0/0 projects up to date`.
**Rejected because:** the specs settled it (`merge-check`, "The
verdict"). The title reads as done to someone scanning the checks list,
and the success row's wording, read for zero Projects, says it is.

## Verification

Tests that change or are added, in `internal/orchestrator`:

- **The record store** (`prstatus_test.go`, on miniredis):
  `ClearConfigInvalid` on a marked record clears it, bumps the version
  once, refreshes the TTL and returns true. On an unmarked record, or no
  record at all, it returns false, bumps nothing and leaves no key.
- **The classification** (`configfetch_test.go`): each kind from its
  error, including a wrapped one, and `configErrorComment`'s three
  replies unchanged.
- **The verdict** (`verdict_test.go`): the new row, its summary, and its
  place in the precedence (invalid, then nothing affected, then no
  Project, then refused).
- **The comment path:** one test per new or changed scenario in the
  specs, each asserting the check runs created or updated and the reply:
  - a draft with an invalid file fails the check;
  - a failed fetch leaves a `1/1 projects up to date` check untouched,
    with no check-run call;
  - a missing file creates no check;
  - `unlock` alone reads nothing and creates no check;
  - `unlock` beside `diff` marks the check;
  - an applied commit turns red;
  - a valid read on an unmarked commit makes no check-run call.
- **The plan's commit** (`pinned_commits_test.go`): an apply that finds
  its plan commit's file invalid is refused, and that commit's record
  is not marked.
- **The automatic path** (`pullrequest_test.go`): marking ready for
  review after a comment's mark clears it. The existing push and fetch
  failure tests are unchanged.
- **Negative checks**, run once and recorded in `tasks.md`: with the
  comment path's mark removed, the draft test fails; with the clear
  removed, both clearing tests fail.

**The checkpoint that matters** is one flow test over the real record
store on miniredis, through both entry points with nothing faked between
them:
1. The automatic plan's fetch fails, and the check fails as `invalid
   turnip.yaml`.
2. A `/turnip diff` comment reads a valid file. The check becomes a new
   in-progress run titled `no projects planned yet`.
3. The plan's result for `web` records changes, and the check reads
   `0/1 projects up to date`.

**In the pilot:** on a draft pull request, break `turnip.yaml` and
comment `/turnip diff`. The `turnip` check fails as `invalid
turnip.yaml`, where today it stays "Expected". The clearing has no
cheap pilot step, since it needs a failed fetch, or a change to
`TURNIP_ALLOWED_IMAGES`, at one commit; the flow test above covers it.

## Risks / Trade-offs

- **A green check can turn red** when a Server setting changes after an
  apply and a comment then reads the file. This is intended (proposal,
  What Changes): the file can no longer be used by this Server.
- **One more Redis round trip on every valid read,** on both paths. It
  is small next to the GitHub calls the same read makes.
- **A mark and a clear can race** on one commit only when two replicas
  read it under different Server settings, during a rollout of
  `TURNIP_ALLOWED_IMAGES`. The last write wins, and the next read on
  the new setting corrects it.
- **`no projects planned yet` can last** when no plan follows the clear
  (a selector that matches nothing, or a pull request that touches no
  Project). It lasts until a plan, a push or a reopen, as today's
  failed check would, but in progress rather than red.

## Migration Plan

None. Records marked before this change are cleared by their commit's
next valid read, which is the fix; the rest expire with their record.
