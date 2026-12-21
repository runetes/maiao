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

func TestPushRecorded(t *testing.T) {
	recorded := func(t *testing.T, headRef, refSHA string) bool {
		t.Helper()
		b := newTestBaseClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			body := ""
			switch r.URL.Path {
			case "/api/v1/repos/owner/repo/pulls/7":
				body = `{"number": 7, "head": {"ref": "` + headRef + `", "label": "maiao.abc"}}`
			case "/api/v1/repos/owner/repo/git/refs/pull/7/head":
				body = `[{"ref": "refs/pull/7/head", "object": {"sha": "` + refSHA + `"}}]`
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		}))
		ok, err := b.PushRecorded(context.Background(), &api.PullRequest{ID: "7"}, "maiao.abc", "new")
		require.NoError(t, err)
		return ok
	}

	t.Run("the pull request holds the pushed commit", func(t *testing.T) {
		assert.True(t, recorded(t, "maiao.abc", "new"))
	})
	t.Run("the pull request was never synced", func(t *testing.T) {
		assert.False(t, recorded(t, "maiao.abc", "old"))
	})
	t.Run("the branch is unknown to Gitea", func(t *testing.T) {
		assert.False(t, recorded(t, "refs/pull/7/head", "new"))
	})
}

func TestPushRecordedReportsAnAPIFailure(t *testing.T) {
	b := newTestBaseClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusInternalServerError, Status: "500", Body: io.NopCloser(strings.NewReader(""))}, nil
	}))

	_, err := b.PushRecorded(context.Background(), &api.PullRequest{ID: "7"}, "maiao.abc", "new")

	assert.Error(t, err)
}
