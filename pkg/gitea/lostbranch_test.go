package gitea

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Gitea reports a head branch it does not know as refs/pull/N/head, and keeps the
// branch's name in the label.
func TestFindSeesThePullRequestWhoseBranchGiteaLost(t *testing.T) {
	b := newTestBaseClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		return firstPageOnly(r, `[{"number": 98, "state": "open", "head": {"ref": "refs/pull/98/head", "label": "maiao.abc123"}, "base": {"ref": "main"}}]`), nil
	}))

	pr, err := b.Find(context.Background(), "maiao.abc123")

	require.NoError(t, err)
	require.NotNil(t, pr)
	assert.Equal(t, "98", pr.ID)
}
