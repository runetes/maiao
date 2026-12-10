package maiao

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/runetes/maiao/pkg/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordingAPI is a testAPI on a forge which can miss a push.
type recordingAPI struct {
	*testAPI
	PushRecordedFunc func(branch, sha string) (bool, error)
}

func (a *recordingAPI) PushRecorded(_ context.Context, _ *api.PullRequest, branch, sha string) (bool, error) {
	return a.PushRecordedFunc(branch, sha)
}

// refspecRepo records every refspec a review pushes.
type refspecRepo struct {
	*pushlessRepo
	pushes []string
	// required holds, per push, what the remote branch had to be at.
	required []string
	// failAt is the push, counting from 1, answered with pushErr.
	failAt  int
	pushErr error
}

func (r *refspecRepo) Push(o *git.PushOptions) error {
	specs := []string{}
	for _, spec := range o.RefSpecs {
		specs = append(specs, string(spec))
	}
	r.pushes = append(r.pushes, strings.Join(specs, " "))
	required := []string{}
	for _, spec := range o.RequireRemoteRefs {
		required = append(required, string(spec))
	}
	r.required = append(r.required, strings.Join(required, " "))
	if len(r.pushes) == r.failAt {
		return r.pushErr
	}
	return nil
}

// captureStderr runs f with os.Stderr redirected, and returns what it wrote there.
// The default verbosity prints no logs, so those lines are all a user is told.
func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "stderr")
	require.NoError(t, err)
	saved := os.Stderr
	os.Stderr = file
	defer func() { os.Stderr = saved }()
	f()
	require.NoError(t, file.Close())
	out, err := os.ReadFile(file.Name())
	require.NoError(t, err)
	return string(out)
}

// reviewRecordedBy sends the three-change stack to a forge answering with recorded.
func reviewRecordedBy(t *testing.T, failAt int, pushErr error, recorded func(branch, sha string) (bool, error)) (*refspecRepo, string, error) {
	t.Helper()
	previousAttempts, previousDelay := pushRecordAttempts, pushRecordDelay
	pushRecordAttempts, pushRecordDelay = 3, 0
	t.Cleanup(func() { pushRecordAttempts, pushRecordDelay = previousAttempts, previousDelay })

	repo, base, head := stackToReview(t)
	withPullRequester(t, &recordingAPI{
		testAPI: &testAPI{
			UpdateFunc: func(_ context.Context, pr *api.PullRequest, _ api.PullRequestOptions) (*api.PullRequest, error) {
				return pr, nil
			},
			EnsureFunc: func(_ context.Context, opts api.PullRequestOptions) (*api.PullRequest, bool, error) {
				return &api.PullRequest{ID: opts.Head, URL: "https://example.com/" + opts.Head}, true, nil
			},
		},
		PushRecordedFunc: recorded,
	})
	pushes := &refspecRepo{pushlessRepo: repo, failAt: failAt, pushErr: pushErr}

	var err error
	stderr := captureStderr(t, func() {
		_, err = sendPrs(context.Background(), pushes, ReviewOptions{Remote: "origin", Branch: "main", RepoPath: repo.url}, base, head)
	})
	return pushes, stderr, err
}

func TestARecordedPushIsNotSentAgain(t *testing.T) {
	repo, stderr, err := reviewRecordedBy(t, 0, nil, func(string, string) (bool, error) { return true, nil })

	require.NoError(t, err)
	assert.Len(t, repo.pushes, 1)
	assert.NotContains(t, stderr, "pushing it again")
}

func TestAForgeWhichIsOnlySlowIsWaitedFor(t *testing.T) {
	asked := 0
	repo, _, err := reviewRecordedBy(t, 0, nil, func(string, string) (bool, error) {
		asked++
		return asked > 1, nil
	})

	require.NoError(t, err)
	assert.Len(t, repo.pushes, 1)
}

// A push of the commit the branch already holds changes nothing, so the forge is not
// told again: the branch has to move away and back.
func TestAMissedPushIsSentAgainThroughAnotherCommit(t *testing.T) {
	asked := 0
	var pushedSHA string
	repo, stderr, err := reviewRecordedBy(t, 0, nil, func(branch, sha string) (bool, error) {
		if branch != "maiao.I222" {
			return true, nil
		}
		pushedSHA = sha
		// Missed for as long as the review waits, recorded once it has pushed again.
		asked++
		return asked > pushRecordAttempts, nil
	})

	require.NoError(t, err)
	require.Len(t, repo.pushes, 3)
	away, back := repo.pushes[1], repo.pushes[2]
	assert.Equal(t, pushedSHA+":refs/heads/maiao.I222", back)
	assert.True(t, strings.HasSuffix(away, ":refs/heads/maiao.I222"), away)
	assert.NotEqual(t, back, away)
	assert.Contains(t, stderr, "https://example.com/maiao.I222")

	// Neither push may overwrite what somebody else put on the branch meanwhile.
	copied, _, _ := strings.Cut(away, ":")
	assert.Equal(t, pushedSHA+":refs/heads/maiao.I222", repo.required[1])
	assert.Equal(t, copied+":refs/heads/maiao.I222", repo.required[2])

	// A branch left on the copy, by an interrupted repair, has to be as good as the
	// commit it copies.
	wt, err := repo.Worktree()
	require.NoError(t, err)
	root := wt.Filesystem.Root()
	for _, format := range []string{"%T", "%P", "%B", "%an <%ae> %ad", "%cn <%ce>"} {
		assert.Equal(t, gitCommand(t, root, "log", "-1", "--format="+format, pushedSHA),
			gitCommand(t, root, "log", "-1", "--format="+format, copied), format)
	}
}

func TestAForgeWhichStillMissesThePushIsReported(t *testing.T) {
	_, stderr, err := reviewRecordedBy(t, 0, nil, func(branch, _ string) (bool, error) {
		return branch != "maiao.I111", nil
	})

	require.NoError(t, err)
	assert.Contains(t, stderr, "still has not recorded")
}

func TestAForgeWhichCannotSayIsNotPushedTo(t *testing.T) {
	repo, stderr, err := reviewRecordedBy(t, 0, nil, func(string, string) (bool, error) {
		return false, errors.New("500")
	})

	require.NoError(t, err)
	assert.Len(t, repo.pushes, 1)
	assert.Contains(t, stderr, "could not check")
}

// The branch has then moved since the review pushed it, so it is somebody else's to
// say what it holds.
func TestABranchWhichCannotBeMovedAwayIsLeftAlone(t *testing.T) {
	refused := errors.New("remote ref required to be elsewhere")
	repo, stderr, err := reviewRecordedBy(t, 2, refused, func(branch, _ string) (bool, error) {
		return branch != "maiao.I111", nil
	})

	require.NoError(t, err)
	assert.Len(t, repo.pushes, 2)
	assert.Contains(t, stderr, "left maiao.I111 as it is")
}

func TestAFailureToPutABranchBackFailsTheReview(t *testing.T) {
	refused := errors.New("push refused")
	_, _, err := reviewRecordedBy(t, 3, refused, func(string, string) (bool, error) { return false, nil })

	assert.ErrorIs(t, err, refused)
}
