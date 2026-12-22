package orchestrator

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/turnip-sh/turnip/internal/config"
	"github.com/turnip-sh/turnip/internal/github"
)

// invalidConfigCheckYAML names an explicit image that only the catalog's
// Allowed list can allow, so the same file is valid or invalid depending on
// the Orchestrator's catalog.
const invalidConfigCheckYAML = `
schemaVersion: v1alpha3
projects:
  - name: web
    directory: web
    uses: ghcr.io/acme/web@v1
    whenModified:
      - "web/**"
`

const (
	invalidConfigCheckInvalidWarning = "The turnip configuration is invalid, so no operations ran."
	invalidConfigCheckMissingWarning = "No turnip configuration was found in this repository"
	invalidConfigCheckFetchCaution   = "Fetching the turnip configuration failed, so no operations ran."
)

// invalidConfigCheckClient is a comment client with GitHub's check runs
// modeled. It counts check-run calls and can make GetFile fail with an
// error other than github.ErrFileNotFound.
type invalidConfigCheckClient struct {
	*fakeCommentEventClient
	checks     *fakeChecksClient
	getFileErr error
	calls      atomic.Int32
}

func (c *invalidConfigCheckClient) GetFile(ctx context.Context, owner, repo, path, ref string) ([]byte, error) {
	if c.getFileErr != nil {
		return nil, c.getFileErr
	}
	return c.fakeCommentEventClient.GetFile(ctx, owner, repo, path, ref)
}

func (c *invalidConfigCheckClient) CreateCheckRun(ctx context.Context, owner, repo string, opts github.CheckRunOptions) (int64, error) {
	c.calls.Add(1)
	return c.checks.CreateCheckRun(ctx, owner, repo, opts)
}

func (c *invalidConfigCheckClient) UpdateCheckRun(ctx context.Context, owner, repo string, id int64, opts github.CheckRunOptions) error {
	c.calls.Add(1)
	return c.checks.UpdateCheckRun(ctx, owner, repo, id, opts)
}

func invalidConfigCheckCatalog(t *testing.T, allowImage bool) config.Catalog {
	t.Helper()
	var allowed []config.Entry
	if allowImage {
		entry, err := config.ParseEntry("helmfile:ghcr.io/acme/web@*", []string{"helmfile", "pulumi"})
		require.NoError(t, err)
		allowed = []config.Entry{entry}
	}
	return NewCatalog(testRegistry(), allowed)
}

func invalidConfigCheckFixture(t *testing.T, yaml string, draft bool) (*Orchestrator, *invalidConfigCheckClient) {
	t.Helper()
	o := testCommentOrchestrator(t, &fakeLockManager{})
	o.catalog = invalidConfigCheckCatalog(t, false)
	files := map[string][]byte{}
	if yaml != "" {
		files["turnip.yaml"] = []byte(yaml)
	}
	return o, &invalidConfigCheckClient{
		fakeCommentEventClient: &fakeCommentEventClient{
			permission: "write",
			files:      files,
			pr:         &github.PullRequest{Number: 42, HeadSHA: "abc", Open: true, Draft: draft, HeadRepo: github.Repository{Owner: "owner", Name: "repo"}},
		},
		checks: newFakeChecksClient(),
	}
}

// invalidConfigCheckApplied leaves the commit with `web` applied and a
// succeeded check reading 1/1 projects up to date.
func invalidConfigCheckApplied(t *testing.T, o *Orchestrator, client *invalidConfigCheckClient) {
	t.Helper()
	require.NoError(t, o.records.WriteOutcome(context.Background(), commentRef, "web", ProjectEntry{Outcome: OutcomeApplied, Operation: "apply"}))
	require.NoError(t, o.publishAggregate(context.Background(), client, commentRef))
	run := client.checks.current()
	require.NotNil(t, run)
	require.Equal(t, "1/1 projects up to date", run.Title)
	require.Equal(t, "success", run.Conclusion)
	client.calls.Store(0)
}

func invalidConfigCheckComment(t *testing.T, o *Orchestrator, client *invalidConfigCheckClient, body string) {
	t.Helper()
	require.NoError(t, callHandleIssueComment(o, client, commentEvent(body, "alice")))
}

func TestInvalidConfigCheck_DraftWithInvalidFile(t *testing.T) {
	o, client := invalidConfigCheckFixture(t, invalidConfigCheckYAML, true)

	invalidConfigCheckComment(t, o, client, "/turnip diff")

	posted := client.postedComments()
	require.Len(t, posted, 1)
	assert.Contains(t, posted[0], "[!WARNING]")
	assert.Contains(t, posted[0], invalidConfigCheckInvalidWarning)
	run := client.checks.current()
	require.NotNil(t, run)
	assert.Equal(t, "invalid turnip.yaml", run.Title)
	assert.Equal(t, "completed", run.Status)
	assert.Equal(t, "failure", run.Conclusion)
}

func TestInvalidConfigCheck_FailedFetchLeavesTheCheck(t *testing.T) {
	o, client := invalidConfigCheckFixture(t, invalidConfigCheckYAML, false)
	o.catalog = invalidConfigCheckCatalog(t, true)
	invalidConfigCheckApplied(t, o, client)
	client.getFileErr = errors.New("github: 403 rate limited")

	invalidConfigCheckComment(t, o, client, "/turnip diff")

	posted := client.postedComments()
	require.Len(t, posted, 1)
	assert.Contains(t, posted[0], "[!CAUTION]")
	assert.Contains(t, posted[0], invalidConfigCheckFetchCaution)
	assert.Zero(t, client.calls.Load(), "no check-run call")
	run := client.checks.current()
	require.NotNil(t, run)
	assert.Equal(t, "1/1 projects up to date", run.Title)
	assert.Equal(t, "success", run.Conclusion)
}

func TestInvalidConfigCheck_MissingConfigurationCreatesNoCheck(t *testing.T) {
	o, client := invalidConfigCheckFixture(t, "", false)

	invalidConfigCheckComment(t, o, client, "/turnip diff")

	posted := client.postedComments()
	require.Len(t, posted, 1)
	assert.Contains(t, posted[0], "[!WARNING]")
	assert.Contains(t, posted[0], invalidConfigCheckMissingWarning)
	assert.Zero(t, client.calls.Load(), "no check-run call")
	assert.Nil(t, client.checks.current())
}

func TestInvalidConfigCheck_UnlockAloneReadsNothing(t *testing.T) {
	o, client := invalidConfigCheckFixture(t, invalidConfigCheckYAML, false)
	require.NoError(t, o.records.WriteOutcome(context.Background(), commentRef, "web", ProjectEntry{Outcome: OutcomeAwaitingApply}))
	before := readTestRecord(t, o, commentRef)

	invalidConfigCheckComment(t, o, client, "/turnip unlock")

	assert.Empty(t, client.getFileCallLog(), "no fetch")
	assert.Equal(t, before, readTestRecord(t, o, commentRef))
	assert.Zero(t, client.calls.Load(), "no check-run call")
	assert.Nil(t, client.checks.current())
	for _, body := range client.postedComments() {
		assert.NotContains(t, body, invalidConfigCheckInvalidWarning)
	}
}

func TestInvalidConfigCheck_UnlockBesideDiffMarksTheCommit(t *testing.T) {
	o, client := invalidConfigCheckFixture(t, invalidConfigCheckYAML, false)

	invalidConfigCheckComment(t, o, client, "/turnip unlock\n/turnip diff")

	posted := client.postedComments()
	require.Len(t, posted, 2, "the unlock's reply, then the warning once")
	assert.NotContains(t, posted[0], invalidConfigCheckInvalidWarning)
	assert.Contains(t, posted[1], invalidConfigCheckInvalidWarning)
	run := client.checks.current()
	require.NotNil(t, run)
	assert.Equal(t, "invalid turnip.yaml", run.Title)
	assert.Equal(t, "failure", run.Conclusion)
}

func TestInvalidConfigCheck_AppliedCommitFailsWhenImageNoLongerAllowed(t *testing.T) {
	o, client := invalidConfigCheckFixture(t, invalidConfigCheckYAML, false)
	o.catalog = invalidConfigCheckCatalog(t, true)
	invalidConfigCheckApplied(t, o, client)
	o.catalog = invalidConfigCheckCatalog(t, false)

	invalidConfigCheckComment(t, o, client, "/turnip diff web")

	run := client.checks.current()
	require.NotNil(t, run)
	assert.Equal(t, "invalid turnip.yaml", run.Title)
	assert.Equal(t, "failure", run.Conclusion)
}

func TestInvalidConfigCheck_ValidReadOnUnmarkedCommitCreatesNoCheck(t *testing.T) {
	o, client := invalidConfigCheckFixture(t, invalidConfigCheckYAML, false)
	o.catalog = invalidConfigCheckCatalog(t, true)

	// A selector matching no project reads the configuration and runs nothing.
	invalidConfigCheckComment(t, o, client, "/turnip diff nomatch")

	assert.NotEmpty(t, client.getFileCallLog(), "the configuration was read")
	assert.Zero(t, client.calls.Load(), "no check-run call")
	assert.Nil(t, client.checks.current())
}

// A valid read with no mark to clear leaves a published check alone too:
// publishing it again would send GitHub an update that changes nothing.
func TestInvalidConfigCheck_ValidReadLeavesAPublishedCheckAlone(t *testing.T) {
	o, client := invalidConfigCheckFixture(t, invalidConfigCheckYAML, false)
	o.catalog = invalidConfigCheckCatalog(t, true)
	invalidConfigCheckApplied(t, o, client)

	invalidConfigCheckComment(t, o, client, "/turnip diff nomatch")

	assert.NotEmpty(t, client.getFileCallLog(), "the configuration was read")
	assert.Zero(t, client.calls.Load(), "no check-run call")
	run := client.checks.current()
	require.NotNil(t, run)
	assert.Equal(t, "1/1 projects up to date", run.Title)
}

func TestInvalidConfigCheck_ReadyForReviewClearsACommentsMark(t *testing.T) {
	o, client := invalidConfigCheckFixture(t, invalidConfigCheckYAML, true)

	invalidConfigCheckComment(t, o, client, "/turnip diff")
	require.True(t, readTestRecord(t, o, commentRef).ConfigInvalid, "the comment marked the commit")
	run := client.checks.current()
	require.NotNil(t, run)
	require.Equal(t, "invalid turnip.yaml", run.Title)

	o.catalog = invalidConfigCheckCatalog(t, true)
	event := &github.WebhookEvent{
		Action:       "ready_for_review",
		Repository:   github.Repository{Owner: "owner", Name: "repo"},
		PullRequest:  &github.PullRequest{Number: 42, HeadSHA: "abc", Draft: false, HeadRepo: github.Repository{Owner: "owner", Name: "repo"}},
		Installation: github.Installation{ID: 1},
	}
	o.installationClient = func(int64) github.GitHubClient { return client }
	require.NoError(t, o.HandlePullRequest(context.Background(), event))

	assert.False(t, readTestRecord(t, o, commentRef).ConfigInvalid, "the automatic read cleared the mark")
	run = client.checks.current()
	require.NotNil(t, run)
	assert.NotEqual(t, "invalid turnip.yaml", run.Title)
}
