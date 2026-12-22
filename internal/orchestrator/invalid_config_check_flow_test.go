package orchestrator

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/turnip-sh/turnip/internal/github"
	"github.com/turnip-sh/turnip/internal/lock"
	"github.com/turnip-sh/turnip/internal/rpc"
)

// Feature: fix-invalid-config-check-on-comment, task 5.1. The clearing
// sequence end to end on the real record store: the automatic plan's fetch
// fails, a comment then reads the file, and the plan's result arrives.

// invalidConfigCheckFlowClient is a comment-event client with GitHub's check
// runs modeled, whose next GetFile can be made to fail.
type invalidConfigCheckFlowClient struct {
	*fakeCommentEventClient
	checks   *fakeChecksClient
	failNext atomic.Bool
}

func (c *invalidConfigCheckFlowClient) GetFile(ctx context.Context, owner, repo, path, ref string) ([]byte, error) {
	if c.failNext.CompareAndSwap(true, false) {
		return nil, errors.New("503 service unavailable")
	}
	return c.fakeCommentEventClient.GetFile(ctx, owner, repo, path, ref)
}

func (c *invalidConfigCheckFlowClient) CreateCheckRun(ctx context.Context, owner, repo string, opts github.CheckRunOptions) (int64, error) {
	return c.checks.CreateCheckRun(ctx, owner, repo, opts)
}

func (c *invalidConfigCheckFlowClient) UpdateCheckRun(ctx context.Context, owner, repo string, id int64, opts github.CheckRunOptions) error {
	return c.checks.UpdateCheckRun(ctx, owner, repo, id, opts)
}

// invalidConfigCheckFlowRunID is the id of the run current() reads.
func invalidConfigCheckFlowRunID(c *invalidConfigCheckFlowClient) int64 {
	c.checks.mu.Lock()
	defer c.checks.mu.Unlock()
	var id int64
	latest := -1
	for rid, run := range c.checks.runs {
		if run.opts.Name == aggregateCheckName && run.updated > latest {
			id, latest = rid, run.updated
		}
	}
	return id
}

func TestInvalidConfigCheckFlow_LaterCommentClearsTheMark(t *testing.T) {
	rc := newTestRedisClient(t)
	locks := lock.NewRedisLockManager(rc, testRecords)
	client := &invalidConfigCheckFlowClient{fakeCommentEventClient: replicaClient(), checks: newFakeChecksClient()}
	o := newReplica(t, rc, locks, &fakeJobCreator{t: t}, client)
	ctx := context.Background()
	pr := openPR()
	ref := prRef{Owner: "owner", Repo: "repo", PRNumber: pr.Number, HeadSHA: pr.HeadSHA}

	// Step 1: the automatic plan's fetch fails.
	client.failNext.Store(true)
	require.NoError(t, o.HandlePullRequest(ctx, &github.WebhookEvent{
		Type:         "pull_request",
		Action:       "synchronize",
		Repository:   github.Repository{Owner: "owner", Name: "repo"},
		PullRequest:  &github.PullRequest{Number: pr.Number, HeadSHA: pr.HeadSHA, HeadRepo: pr.HeadRepo},
		Installation: github.Installation{ID: 1},
	}))
	assert.True(t, readTestRecord(t, o, ref).ConfigInvalid, "the failed fetch marks the commit")
	failed := client.checks.current()
	require.NotNil(t, failed)
	assert.Equal(t, "failure", failed.Conclusion)
	assert.Equal(t, invalidConfigTitle(), failed.Title)
	failedID := invalidConfigCheckFlowRunID(client)

	// Step 2: a comment reads the file, finds it valid, and clears the mark.
	require.NoError(t, o.HandleIssueComment(ctx, commentEvent("/turnip diff web", "alice")))
	id := awaitOperation(t, o, "web", "diff")
	assert.False(t, readTestRecord(t, o, ref).ConfigInvalid, "the valid read clears the mark")
	cur := client.checks.current()
	require.NotNil(t, cur)
	assert.NotEqual(t, failedID, invalidConfigCheckFlowRunID(client), "a new run is published")
	assert.Equal(t, "in_progress", cur.Status)
	assert.Equal(t, noProjectsPlannedTitle(), cur.Title)
	client.checks.mu.Lock()
	first := client.checks.runs[failedID].opts
	client.checks.mu.Unlock()
	assert.Equal(t, "failure", first.Conclusion, "the failed run is not reopened")

	// Step 3: the plan's result takes over the verdict.
	require.NoError(t, o.HandleResult(ctx, id, rpc.OperationResult{Success: true, Output: "plan output", Changes: rpc.ChangeSummary{Change: 1}}))
	require.Eventually(t, func() bool {
		c := client.checks.current()
		return c != nil && c.Status == "in_progress" && c.Title == "0/1 projects up to date"
	}, 5*time.Second, time.Millisecond, "the plan's outcome sets the verdict")
	assert.Contains(t, client.checks.current().Summary, "- `web`: planned, awaiting apply")
}
