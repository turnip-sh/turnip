package orchestrator

import (
	"context"
	"log/slog"

	"github.com/turnip-sh/turnip/internal/github"
)

// recordConfigRead applies what a read of turnip.yaml found to the commit's
// record and the aggregate check. A valid read clears an invalid-config mark
// and publishes only when it cleared one. An invalid read marks the commit
// and publishes. An unreadable file marks it only on the automatic path,
// where nothing else would report it. A missing file changes nothing. A
// failure is logged and the caller goes on.
func (o *Orchestrator) recordConfigRead(ctx context.Context, client github.GitHubClient, ref prRef, read configRead, automatic bool) {
	switch {
	case read == configValid:
		cleared, err := o.records.ClearConfigInvalid(ctx, ref)
		if err == nil && cleared {
			err = o.publishAggregate(ctx, client, ref)
		}
		if err != nil {
			slog.ErrorContext(ctx, "clearing the invalid configuration mark", "owner", ref.Owner, "repo", ref.Repo, "pr_number", ref.PRNumber, "error", err)
		}
	case read == configInvalid, read == configFetchFailed && automatic:
		o.markWholeCommitFact(ctx, client, ref, o.records.MarkConfigInvalid)
	}
}
