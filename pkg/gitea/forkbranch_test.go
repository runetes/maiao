package gitea

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The label carries no owner, so a pull request from a fork whose branch is named
// alike must not be taken for the change's own.
func TestFindLeavesAForksPullRequestAlone(t *testing.T) {
	b := newTestBaseClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		return firstPageOnly(r, `[{"number": 98, "state": "open", "head": {"ref": "refs/pull/98/head", "label": "maiao.abc123", "repo_id": 2}, "base": {"ref": "main", "repo_id": 1}}]`), nil
	}))

	pr, err := b.Find(context.Background(), "maiao.abc123")

	require.NoError(t, err)
	assert.Nil(t, pr)
}
