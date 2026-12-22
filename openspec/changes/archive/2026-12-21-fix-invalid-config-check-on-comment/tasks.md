# Tasks

**The checkpoint that matters is task 5.1**, the clearing sequence end
to end on the real record store. The automatic plan's fetch fails, a
comment then reads the file, and the plan's result arrives. It is the
only test that crosses every piece this change touches, with nothing
faked between them:
- the automatic path marking a failed fetch through the shared method
  (design Decision 2);
- the comment path classifying a valid read (Decision 1) and clearing
  the mark with the script (Decision 3);
- publishing a cleared record as a new in-progress run titled `no
  projects planned yet` (Decision 4);
- the plan's Outcome taking over the verdict.

The other tests check each piece with the rest faked.

Within a wave, tasks touch disjoint files.

## 1. The record store and the verdict (`internal/orchestrator`)

- [x] 1.1 Implement design Decision 3 in `prstatus.go`:
  `ClearConfigInvalid(ctx, ref) (cleared bool, err error)` on
  `recordStore`. It runs the design's script through `client.Eval`, as
  `record.go`'s scripts do, passing the record's key and `prStatusTTL`
  in seconds.

  Tests in `prstatus_test.go`, on miniredis, named
  `TestClearConfigInvalid_*`:
  - on a record marked by `MarkConfigInvalid`, it returns true, the
    record reads `ConfigInvalid` false, the version is one higher, and
    the key's TTL is `prStatusTTL` again;
  - on a record with Outcomes and no mark, it returns false, and the
    version and the Outcomes are unchanged;
  - on a commit with no record, it returns false and no key exists
    afterward.

  Verify: `go test ./internal/orchestrator/ -run 'TestClearConfigInvalid_'
  -race` passes.
  - _Delta: merge-check (Whole-commit facts)_

- [x] 1.2 Implement design Decision 4 in `verdict.go` and `titles.go`:
  - **`verdictFor`** gains a row after nothing affected and before the
    refusals. No Project in the record gives in progress, titled from
    a new `noProjectsPlannedTitle()`, with the summary `No project has
    been planned on this commit yet.`.
  - **`noProjectsPlannedTitle`** sits beside `noProjectsAffectedTitle`
    and returns `no projects planned yet`.
  - `shouldPublish` is unchanged.

  Tests:
  - `verdict_test.go`: the row's status, title and summary, and its
    place in `TestVerdictFor_Precedence` (an invalid record with no
    Project still fails; a nothing-affected one is still skipped).
  - `titles_test.go`: the new title.

  Verify: `go test ./internal/orchestrator/ -run 'TestVerdictFor|TestTitles'
  -race` and `go test ./test/style/` pass.
  - _Delta: merge-check (The verdict)_

## 2. One classification of a read (`internal/orchestrator`)

- [x] 2.1 Implement design Decision 1 in `configfetch.go`:
  - an unexported kind type with four values: valid, missing,
    invalid, fetch failed;
  - one function that maps `fetchConfig`'s error to a kind, a nil
    error being valid, using the tests `configErrorComment` makes
    today;
  - `configErrorComment` switches on that kind instead of testing the
    errors itself.

  Tests in `configfetch_test.go`, named `TestConfigRead_*`: each kind
  from its error, including
  an error wrapped with `fmt.Errorf("...: %w", err)`. The three
  existing `TestConfigErrorComment_*` tests pass unchanged.

  Verify: `go test ./internal/orchestrator/ -run 'ConfigErrorComment|TestConfigRead_'
  -race` passes.
  - _Delta: configuration (Replies for a missing, invalid or unreadable configuration)_

## 3. Both paths apply the read (`internal/orchestrator`)

- [x] 3.1 Implement design Decision 2 in `pullrequest.go` and
  `comment.go`. It needs tasks 1.1 and 2.1.
  - **One method on the Orchestrator** takes the read's kind, the path
    and the commit's `prRef`, and applies the design's table:
    - **clear** calls `ClearConfigInvalid`, and publishes only when it
      returns true;
    - **mark** calls `MarkConfigInvalid` and publishes;
    - a failure is logged with the fields `markAutomaticVerdict` logs
      today, and the caller goes on.
  - **The helper,** `markAutomaticVerdict` today, is renamed for what
    it now does, since both paths use it. The nothing-affected mark
    keeps using it.
  - **The automatic path** calls the method right after its
    `fetchConfig`, before the missing-file return, the nothing-affected
    mark or the plans.
  - **The comment path** calls it right after its `fetchConfig`,
    before the command loop, with the `prRef` of the head commit
    `GetPullRequest` returned, which is the ref `executeOne` records
    on. A comment that does not fetch the configuration does not call
    it.

  The existing tests stay green as they are:
  - `aggregate_wiring_test.go`, `pullrequest_test.go`, `comment_test.go`,
    `unlock_config_test.go`;
  - the property tests.

  A test that asserts today's gap (a comment's invalid read leaving the
  record unmarked) is reversed, not deleted, and recorded below.

  Verify: `go build ./...` and `go test ./internal/orchestrator/ -race`
  pass.
  - _Delta: merge-check (Whole-commit facts); configuration (Replies for a missing, invalid or unreadable configuration)_

## 4. Scenario tests

- [x] 4.1 Add `invalid_config_check_test.go`, with one test per new or
  changed scenario of the two deltas that task 5.1 does not cover.
  - **The client** wraps `fakeCommentEventClient` with
    `fakeChecksClient`'s check runs, as `fakeAutoClient` does for the
    automatic path. It adds a knob that makes `GetFile` fail with an
    error other than `github.ErrFileNotFound`.
  - **Helpers stay in this file,** under names task 5.1 does not use.
  - **Each test asserts** the reply posted and the `turnip` check runs
    created or updated, with the title and conclusion:
    - a draft pull request with an invalid file: the check fails as
      `invalid turnip.yaml`, and the reply is the invalid-configuration
      warning;
    - a failed fetch, on a commit whose check reads `1/1 projects up to
      date`: the caution reply, and no check-run call;
    - no configuration: the missing-configuration reply, and no check
      run;
    - `/turnip unlock` alone with an invalid file: no fetch, the record
      unchanged, no check run;
    - `/turnip unlock` and `/turnip diff` with an invalid file: the
      unlock's reply, the warning once, and the check failing;
    - an applied commit (an `applied` Outcome and a succeeded check)
      read under a catalog that no longer allows its image: the check
      fails as `invalid turnip.yaml`;
    - a valid read on a commit with no check: no check-run call;
    - the automatic path: a draft's comment marks it, the
      Orchestrator's catalog is changed to allow the image, and
      `ready_for_review` clears the mark. The check no longer reads
      `invalid turnip.yaml`.

  Verify: `go test ./internal/orchestrator/ -run 'TestInvalidConfigCheck_'
  -race -count=5` passes.
  - _Delta: merge-check (Whole-commit facts; The verdict); configuration (Replies for a missing, invalid or unreadable configuration)_

## 5. Checkpoint: clearing end to end

- [x] 5.1 Add `invalid_config_check_flow_test.go`, over the real record
  store on miniredis and one fake client for both paths, which models
  check runs and can fail `GetFile` once. Its helpers are its own. The
  test steps through the scenario "A later comment clears the mark":
  1. The automatic plan runs with `GetFile` failing: the record is
     marked, and the check fails as `invalid turnip.yaml`.
  2. `/turnip diff web` is commented, the read finds the file valid,
     and the plan is dispatched:
     - the record is no longer marked;
     - a new `turnip` check run is in progress, titled `no projects
       planned yet`, and the failed run is not reopened.
  3. `web`'s plan result arrives through `HandleResult`, with changes:
     the check is in progress, titled `0/1 projects up to date`, with
     the summary line for `web`.

  Verify: `go test ./internal/orchestrator/ -run 'TestInvalidConfigCheckFlow_'
  -race -count=5` passes.
  - _Delta: merge-check (Whole-commit facts; The verdict)_

## 6. Documentation

- [x] 6.1 Update the user docs:
  - **`docs/using/pull-requests.md`, "Draft pull requests":** a
    comment on a draft that finds `turnip.yaml` invalid fails the
    `turnip` check, as a push to a ready pull request does.
  - **`docs/using/pull-requests.md`, the check states table:** a row
    for `no projects planned yet`, in progress: a read found
    `turnip.yaml` valid after it had been marked invalid, and no
    project has been planned on the commit since.
  - **`docs/using/troubleshooting.md`, "Configuration errors":** these
    fail the check whether a push or a comment found them. A failed
    fetch fails it only on a push, and a later read that finds the
    file valid clears it.
  - **`docs/using/troubleshooting.md`, the passage on a configuration
    problem showing at once:** the same.

  Verify: `make docs-check` and `go test ./test/style/` pass.
  - _Delta: merge-check (Whole-commit facts; The verdict); configuration (Replies for a missing, invalid or unreadable configuration)_

## 7. Final checkpoint and archive

- [x] 7.1 `go build ./...` passes, `gofmt -l ./internal ./cmd ./test`
  is clean, and `go vet ./...` passes. `make test` passes with
  `TURNIP_TEST_REDIS_ADDR` set, and `make lint` passes.
- [x] 7.2 The design's negative checks are run on copies, each file
  restored, with the failing tests recorded below:
  - with the comment path's mark removed, the draft test of task 4.1
    fails;
  - with the clear removed, task 5.1 and the `ready_for_review` test of
    task 4.1 fail.
- [x] 7.3 Every scenario of the two deltas maps to a test or a doc
  change, and `make spec-diff CHANGE=fix-invalid-config-check-on-comment`
  shows only the deltas' intended edits.
- [x] 7.4 An intermittent failure is recorded here with its full
  output, not rerun away.
- [x] 7.5 Archive the change (`openspec archive
  fix-invalid-config-check-on-comment`), then update the roadmap:
  - remove the change's row from the open changes;
  - remove it from `operation-scheduling`'s "Depends on" column, and
    reword that proposal's Dependencies bullet to say it no longer
    depends on it, archived on the archive's date;
  - add its pilot check under "Next".

  Check that `make openspec-check` passes.

## Repository owner steps

Not in the graph:

- Review and commit the change, then deploy the Server.
- In the pilot, on a draft pull request, break `turnip.yaml` and
  comment `/turnip diff`. The `turnip` check fails as `invalid
  turnip.yaml`, where before it stayed "Expected". Then remove the note
  from the roadmap's "Next".

## Task Dependency Graph

```json
{
  "waves": [
    { "id": 0, "name": "Record store, verdict, classification and docs", "model": "Sonnet", "effort": "medium", "tasks": ["1.1", "1.2", "2.1", "6.1"] },
    { "id": 1, "name": "Both paths apply the read", "model": "Sonnet", "effort": "medium", "tasks": ["3.1"] },
    { "id": 2, "name": "Scenario tests and clearing end to end", "model": "Sonnet", "effort": "medium", "tasks": ["4.1", "5.1"] },
    { "id": 3, "name": "Final checkpoint and archive", "model": "Opus", "effort": "medium", "tasks": ["7.1", "7.2", "7.3", "7.4", "7.5"] }
  ]
}
```

## Deviations recorded at implementation

- 2026-12-21: Task 1.2. `TestVerdictFor`'s row "an empty record is not
  success" expected `0/0 projects up to date`, the title the new row
  replaces. It now expects `no projects planned yet` and serves as the
  new row's table entry. `TestVerdictFor_Precedence` gained the invalid,
  nothing-affected and bare records with no Project.
- 2026-12-21: Task 2.1. The comments inside `configErrorComment` were
  reworded where they moved into the switch, an em dash among them; the
  rendered strings are unchanged.
- 2026-12-21: Task 3.1. `recordConfigRead` is in a new `configread.go`.
  No existing test or fixture needed a change: none asserted today's
  gap, and every fixture on the new paths already had a record store
  and check-run methods.
- 2026-12-21: Task 4.1. The catalog case names an image allowed only
  through an `Allowed` entry, so dropping the entry makes the same file
  invalid.
- 2026-12-21: Review. A third read of the configuration was not in the
  design: a mutating command reads it at the commit its plan ran at
  (`commandScope.configAt`), and a failure refuses that Project. That
  commit is no longer the head, so the read marks and clears nothing,
  which the code already did.
  - The `merge-check` delta now says so, with the scenario "An apply
    reads its plan's commit". The design's Context and Non-Goals name
    the read.
  - `TestPinnedCommits_ConfigurationAtThePlanCommitRefusesTheApply`
    gained an invalid-file case, and asserts in every case that the
    plan commit's record is not marked and its version is unchanged.
- 2026-12-21: Review. Two doc comments were corrected:
  `markWholeCommitFact` said there is no comment for a failure to join,
  no longer true now that comments use it, and `ClearConfigInvalid`
  gave the wrong reason for being atomic.
- 2026-12-21: Review. The negative checks were run on copies of
  `configread.go`, restoring it each time:
  - with comments not marking, 4 tests failed, the draft test among
    them;
  - with a valid read not clearing, task 5.1's test and the
    `ready_for_review` test failed;
  - with comments marking a failed fetch,
    `TestInvalidConfigCheck_FailedFetchLeavesTheCheck` failed;
  - with a valid read always publishing, no test failed at first:
    `shouldPublish` suppresses it on a commit with no check. The review
    added `TestInvalidConfigCheck_ValidReadLeavesAPublishedCheckAlone`,
    which fails under that breakage, since the publish would update a
    check that already exists.
- 2026-12-21: Task 7.4. No intermittent failure: the new and changed
  tests passed 20 runs under `-race`, and `make test` passed with
  `TURNIP_TEST_REDIS_ADDR` set, the HA tests running.
