package gitea

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/runetes/maiao/pkg/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// answers serves the given statuses in turn, and records the bodies it was sent.
func answers(t *testing.T, bodies *[]string, statuses ...int) *BaseClient {
	t.Helper()
	previous := retryDelay
	retryDelay = 0
	t.Cleanup(func() { retryDelay = previous })
	return newTestBaseClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		sent, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		*bodies = append(*bodies, string(sent))
		require.LessOrEqual(t, len(*bodies), len(statuses), "asked more often than expected")
		status := statuses[len(*bodies)-1]
		return &http.Response{
			StatusCode: status,
			Status:     http.StatusText(status),
			Body:       io.NopCloser(strings.NewReader(`{"number": 7, "state": "open", "base": {"ref": "main"}}`)),
		}, nil
	}))
}

// Gitea answers 500 when its processing of a push deadlocks in the database with an
// edit of the pull request.
func TestAnEditWhichFailsInTheServerIsSentAgain(t *testing.T) {
	sent := []string{}
	b := answers(t, &sent, 500, 502, 201)

	pr, err := b.Update(context.Background(), &api.PullRequest{ID: "7"}, api.PullRequestOptions{Base: "main"})

	require.NoError(t, err)
	assert.Equal(t, "7", pr.ID)
	require.Len(t, sent, 3)
	assert.Equal(t, sent[0], sent[2], "the retry sends the same edit")
}

func TestAnEditWhichKeepsFailingIsReported(t *testing.T) {
	sent := []string{}
	b := answers(t, &sent, 500, 500, 500, 500)

	_, err := b.Update(context.Background(), &api.PullRequest{ID: "7"}, api.PullRequestOptions{Base: "main"})

	assert.Error(t, err)
	assert.Len(t, sent, editAttempts)
}

func TestARefusedEditIsNotSentAgain(t *testing.T) {
	sent := []string{}
	b := answers(t, &sent, 422)

	_, err := b.Update(context.Background(), &api.PullRequest{ID: "7"}, api.PullRequestOptions{Base: "main"})

	assert.Error(t, err)
	assert.Len(t, sent, 1)
}

// A creation which failed in the server may have happened, so it is left to the next
// review, which looks before it creates.
func TestACreationIsNotSentAgain(t *testing.T) {
	sent := []string{}
	b := answers(t, &sent, 500)

	_, err := b.createPR(context.Background(), api.PullRequestOptions{Head: "maiao.abc", Base: "main"})

	assert.Error(t, err)
	assert.Len(t, sent, 1)
}
