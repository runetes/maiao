package maiao

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/runetes/maiao/pkg/api"
	lgit "github.com/runetes/maiao/pkg/git"
)

// How long a forge is given to record a push before it is sent again. A forge records
// pushes from a queue, so the first answer can be early. Variables for the tests.
var (
	pushRecordAttempts = 20
	pushRecordDelay    = 500 * time.Millisecond
)

// resyncMissedPushes sends again the branches the forge holds in git and never acted
// on: its pull request keeps an old head, or no branch at all, and runs no check.
//
// A push of the commit a branch already holds changes nothing, so the forge hears
// nothing and every later review would leave it that way. The branch is moved to a copy
// of its head commit and back instead, which the forge sees as two pushes. The branch
// is never deleted, which would close its pull request, and the copy has the same tree
// and parent, so no other branch contains it and nothing reads as merged.
//
// Each of the two pushes requires the branch to be where this review left it, so that
// a commit added meanwhile, by a bot or another review, is never overwritten.
func resyncMissedPushes(ctx context.Context, repo lgit.Repository, prAPI api.PullRequester, push pushFunc, changes []*change) error {
	verifier, ok := prAPI.(api.PushVerifier)
	if !ok {
		return nil
	}
	for _, change := range changes {
		if recorded(ctx, verifier, change) {
			continue
		}
		fmt.Fprintf(os.Stderr, "%s was not updated by the forge after the push, pushing it again\n", change.pr.URL)
		copied, err := copyCommit(repo, change)
		if err != nil {
			return err
		}
		head, ref := change.head.Hash.String(), "refs/heads/"+change.branch
		if err := push(copied, ref, head); err != nil {
			fmt.Fprintf(os.Stderr, "left %s as it is, it could not be pushed again: %v\n", change.branch, err)
			continue
		}
		if err := push(head, ref, copied); err != nil {
			return fmt.Errorf("pushing %s back, run `git review` once more to restore it: %w", change.branch, err)
		}
		if !recorded(ctx, verifier, change) {
			fmt.Fprintf(os.Stderr, "the forge still has not recorded the push to %s: check %s\n", change.branch, change.pr.URL)
		}
	}
	return nil
}

// recorded reports whether the forge has acted on the push of change, waiting for it
// for a while. A forge which cannot answer is taken to have: the review is done, and
// pushing again on no evidence would restart its checks.
func recorded(ctx context.Context, verifier api.PushVerifier, change *change) bool {
	for attempt := 1; ; attempt++ {
		ok, err := verifier.PushRecorded(ctx, change.pr, change.branch, change.head.Hash.String())
		if err != nil {
			fmt.Fprintf(os.Stderr, "could not check that the forge recorded the push to %s: %v\n", change.branch, err)
			return true
		}
		if ok {
			return true
		}
		if attempt >= pushRecordAttempts {
			return false
		}
		select {
		case <-ctx.Done():
			return true
		case <-time.After(pushRecordDelay):
		}
	}
}

// copyCommit writes a commit differing from the head of change only by its committer
// date, one second later: a branch left on it by an interrupted repair holds the same
// change, message and Change-Id.
func copyCommit(repo lgit.Repository, change *change) (string, error) {
	wt, err := repo.Worktree()
	if err != nil {
		return "", err
	}
	args := []string{"-C", wt.Filesystem.Root(), "commit-tree", change.head.TreeHash.String(), "-F", "-"}
	for _, parent := range change.head.ParentHashes {
		args = append(args, "-p", parent.String())
	}
	cmd := exec.Command("git", args...)
	date := func(t time.Time) string { return fmt.Sprintf("%d %s", t.Unix(), t.Format("-0700")) }
	author, committer := change.head.Author, change.head.Committer
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME="+author.Name, "GIT_AUTHOR_EMAIL="+author.Email, "GIT_AUTHOR_DATE="+date(author.When),
		"GIT_COMMITTER_NAME="+committer.Name, "GIT_COMMITTER_EMAIL="+committer.Email,
		"GIT_COMMITTER_DATE="+date(committer.When.Add(time.Second)),
	)
	cmd.Stdin = strings.NewReader(change.head.Message)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("copying the head of %s: %w", change.branch, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// pushFunc moves the remote ref to sha, only if it is at expected.
type pushFunc func(sha, ref, expected string) error

// pusher sends one branch the way the review sent them all.
func pusher(repo lgit.Repository, options git.PushOptions, host string) pushFunc {
	return func(sha, ref, expected string) error {
		one := options
		one.RefSpecs = []config.RefSpec{config.RefSpec(sha + ":" + ref)}
		one.RequireRemoteRefs = []config.RefSpec{config.RefSpec(expected + ":" + ref)}
		err := retryAfterHostKeyFix(host, func() error { return push(repo, &one) })
		if err == git.NoErrAlreadyUpToDate {
			return nil
		}
		return err
	}
}
