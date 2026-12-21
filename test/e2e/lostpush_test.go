//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/runetes/maiao/pkg/credentials"
	"github.com/stretchr/testify/require"
)

// A push Gitea never processed leaves the git ref moved and Gitea unaware of it. maiao
// builds before 2026-11-27 did this on every SSH push, so repositories hold pull
// requests in that state, and a dropped connection can still produce it.

// lostPush sends the commits with go-git's own SSH client, which hangs up as soon as
// Gitea reports the push, killing the post-receive which records it. This package must
// not import pkg/maiao, which replaces that client.
func (s *stack) lostPush() {
	s.t.Helper()
	repo, err := git.PlainOpen(s.dir)
	require.NoError(s.t, err)
	endpoint, err := transport.NewEndpoint(s.forge.RemoteURL())
	require.NoError(s.t, err)
	refspecs := []config.RefSpec{}
	for _, c := range s.local() {
		refspecs = append(refspecs, config.RefSpec(c.sha+":refs/heads/"+c.branch))
	}
	require.NoError(s.t, repo.Push(&git.PushOptions{
		RemoteName: "origin", RefSpecs: refspecs, Force: true,
		Auth: &credentials.GitAuth{Endpoint: endpoint},
	}))
	// Gitea processes what it did receive from a queue.
	time.Sleep(3 * time.Second)
}

// openByHand opens the pull requests of the stack as the maiao run which lost the push
// went on to do.
func (s *stack) openByHand(g *giteaForge) {
	s.t.Helper()
	base := s.defaultBranch
	for _, c := range s.local() {
		require.NoError(s.t, g.do(context.Background(), http.MethodPost, fmt.Sprintf("/repos/%s/pulls", g.slug),
			map[string]string{"head": c.branch, "base": base, "title": c.subject}, nil))
		base = c.branch
	}
}

func TestStackRecoversFromALostPush(t *testing.T) {
	g, why := newGiteaForge()
	if g == nil {
		t.Skip(why)
	}
	gitea := g.(*giteaForge)
	if env("MAIAO_E2E_GITEA_SSH") != "1" {
		t.Skip("only an SSH push can be lost on demand: set MAIAO_E2E_GITEA_SSH=1")
	}

	numbers := func(s *stack) []string {
		s.t.Helper()
		out := []string{}
		for _, c := range s.local() {
			prs, err := gitea.PullRequestsForHead(context.Background(), c.branch)
			require.NoError(s.t, err)
			for _, pr := range prs {
				out = append(out, pr.Number)
			}
		}
		return out
	}

	scenarios := []struct {
		name   string
		damage func(s *stack)
	}{
		{"an update was lost", func(s *stack) {
			_, err := s.review("before")
			require.NoError(s.t, err)
			s.edit(amendAt(0, "x.txt"))
			s.lostPush()
		}},
		{"the first push was lost", func(s *stack) {
			s.lostPush()
			s.openByHand(gitea)
		}},
		{"the first push was lost, and the stack is then reordered", func(s *stack) {
			s.lostPush()
			s.openByHand(gitea)
			s.edit(func(todo []string) []string { return []string{todo[1], todo[0]} })
		}},
		// The new pull request is opened on a branch Gitea does not know, before
		// anything has repaired it.
		{"the first push was lost, and a commit is then added", func(s *stack) {
			s.lostPush()
			s.openByHand(gitea)
			s.commitFile("on-top")
		}},
		{"a closed pull request lost its branch", func(s *stack) {
			_, err := s.review("before")
			require.NoError(s.t, err)
			c := s.local()[1]
			prs, err := gitea.PullRequestsForHead(context.Background(), c.branch)
			require.NoError(s.t, err)
			n, err := strconv.Atoi(prs[0].Number)
			require.NoError(s.t, err)
			require.NoError(s.t, gitea.Close(context.Background(), strconv.Itoa(n)))
			require.NoError(s.t, gitea.DeleteBranch(context.Background(), c.branch))
		}},
	}

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			s := newStack(t, gitea, 2)
			scenario.damage(s)
			before := numbers(s)

			_, err := s.review("recover")
			require.NoError(t, err)
			s.assertStackPublished(gitea)
			if len(before) > 0 {
				require.Subset(t, numbers(s), before, "the damaged pull requests are repaired")
				require.Len(t, numbers(s), len(s.local()), "and not replaced: one per commit, in any state")
			}

			_, err = s.review("again")
			require.NoError(t, err)
			s.assertStackPublished(gitea)
		})
	}
}
