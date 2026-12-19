//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The scenarios here are what happens to a stack over its life, on Gitea: commits are
// amended, dropped, inserted and squashed, changes are merged from the bottom, and the
// default branch moves. After every review the same thing has to be true, so they share
// one assertion: assertStackPublished.

// publishedCommit is a local commit of the stack under review.
type publishedCommit struct {
	sha     string
	subject string
	branch  string
}

// local lists the commits between the default branch and HEAD, bottom first.
func (s *stack) local() []publishedCommit {
	s.t.Helper()
	out := run(s.t, s.dir, nil, "git", "log", "--reverse",
		"--format=%H%x00%s%x00%(trailers:key=Change-Id,valueonly,separator=%x2C)",
		"origin/"+s.defaultBranch+"..HEAD")
	commits := []publishedCommit{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\x00")
		require.Len(s.t, fields, 3)
		commits = append(commits, publishedCommit{sha: fields[0], subject: fields[1], branch: "maiao." + fields[2]})
	}
	return commits
}

type giteaPull struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Merged bool   `json:"merged"`
	Head   struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

func (g *giteaForge) pull(ctx context.Context, number string) (giteaPull, error) {
	var pr giteaPull
	err := g.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/pulls/%s", g.slug, number), nil, &pr)
	return pr, err
}

// branchSHA is the commit Gitea's own branch table holds, which is not the same as the
// git ref: a push whose post-receive never ran moves the ref and not the table. An
// absent branch is an empty string.
func (g *giteaForge) branchSHA(ctx context.Context, branch string) (string, error) {
	var b struct {
		Commit struct {
			ID string `json:"id"`
		} `json:"commit"`
	}
	err := g.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/branches/%s", g.slug, branch), nil, &b)
	if err != nil && strings.Contains(err.Error(), "404") {
		return "", nil
	}
	return b.Commit.ID, err
}

// merge lands a pull request the way a reviewer does. Gitea answers "try again later"
// while it is still computing whether the pull request is mergeable.
func (s *stack) merge(g *giteaForge, number string, deleteBranch bool) {
	s.t.Helper()
	var err error
	for attempt := 0; attempt < 30; attempt++ {
		err = g.do(context.Background(), http.MethodPost, fmt.Sprintf("/repos/%s/pulls/%s/merge", g.slug, number),
			map[string]any{"Do": "rebase", "delete_branch_after_merge": deleteBranch}, nil)
		if err == nil {
			return
		}
		time.Sleep(time.Second)
	}
	s.fatalf("merging #%s: %v", number, err)
}

// assertStackPublished is the whole promise of `git review`: each local commit has one
// open pull request, holding that commit, stacked on the one below it, and Gitea's
// branch table agrees with it.
func (s *stack) assertStackPublished(g *giteaForge) {
	s.t.Helper()
	base := s.defaultBranch
	for _, c := range s.local() {
		var problem string
		for attempt := 0; attempt < 20; attempt++ {
			problem = s.publicationProblem(g, c, base)
			if problem == "" {
				if attempt > 0 {
					s.t.Logf("%s: published after %d polls", c.subject, attempt)
				}
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		assert.Empty(s.t, problem, "commit %q (%s)", c.subject, c.sha[:8])
		base = c.branch
	}
}

func (s *stack) publicationProblem(g *giteaForge, c publishedCommit, base string) string {
	ctx := context.Background()
	prs, err := g.PullRequestsForHead(ctx, c.branch)
	if err != nil {
		return err.Error()
	}
	open := []string{}
	for _, pr := range prs {
		if pr.State == "open" {
			open = append(open, pr.Number)
		}
	}
	if len(open) != 1 {
		return fmt.Sprintf("want one open pull request, got %v", prs)
	}
	pr, err := g.pull(ctx, open[0])
	if err != nil {
		return err.Error()
	}
	branch, err := g.branchSHA(ctx, c.branch)
	if err != nil {
		return err.Error()
	}
	// What the pull request page and CI run on, which only Gitea's processing of a push
	// moves.
	var refs []struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := g.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/git/refs/pull/%d/head", g.slug, pr.Number), nil, &refs); err != nil {
		return err.Error()
	}
	switch {
	case len(refs) != 1 || refs[0].Object.SHA != c.sha:
		return fmt.Sprintf("#%d was never synced: refs/pull is %v", pr.Number, refs)
	case pr.Head.Ref != c.branch:
		return fmt.Sprintf("#%d has lost its branch: head is %s", pr.Number, pr.Head.Ref)
	case pr.Head.SHA != c.sha:
		return fmt.Sprintf("#%d holds %s", pr.Number, pr.Head.SHA)
	case pr.Base.Ref != base:
		return fmt.Sprintf("#%d targets %s, want %s", pr.Number, pr.Base.Ref, base)
	case branch != c.sha:
		return fmt.Sprintf("Gitea's branch table has %q for %s", branch, c.branch)
	}
	return ""
}

func (s *stack) git(args ...string) string {
	s.t.Helper()
	return run(s.t, s.dir, []string{"HOME=" + s.home}, "git", args...)
}

// commitFile adds a change of its own, with its own Change-Id.
func (s *stack) commitFile(name string) {
	s.t.Helper()
	id := "I" + randomHex(20)
	require.NoError(s.t, os.WriteFile(filepath.Join(s.dir, fmt.Sprintf("file-%s-%s.txt", name, id[1:9])), []byte(id+"\n"), 0o644))
	s.git("add", "-A")
	s.git("commit", "--quiet", "-m", fmt.Sprintf("test: %s\n\nChange-Id: %s", name, id))
	s.changes = append(s.changes, change{
		name: name, changeID: id, branch: "maiao." + id,
		sha: strings.TrimSpace(s.git("rev-parse", "HEAD")),
	})
}

// edit runs a non-interactive rebase after letting rewrite change the todo list.
func (s *stack) edit(rewrite func(todo []string) []string) {
	s.t.Helper()
	commits := s.local()
	todo := []string{}
	for _, c := range commits {
		todo = append(todo, "pick "+c.sha)
	}
	file := filepath.Join(s.t.TempDir(), "todo")
	require.NoError(s.t, os.WriteFile(file, []byte(strings.Join(rewrite(todo), "\n")+"\n"), 0o644))
	run(s.t, s.dir, []string{"HOME=" + s.home, "GIT_SEQUENCE_EDITOR=cp " + file, "GIT_EDITOR=true"},
		"git", "rebase", "-i", "--quiet", "origin/"+s.defaultBranch)
}

// amend rewrites the commit at position i, keeping its message and so its Change-Id.
func amendAt(i int, file string) func([]string) []string {
	return func(todo []string) []string {
		line := fmt.Sprintf("exec echo amended >> %s && git add %s && git commit --quiet --amend --no-edit", file, file)
		return append(todo[:i+1:i+1], append([]string{line}, todo[i+1:]...)...)
	}
}

func TestStackLifecycle(t *testing.T) {
	g, why := newGiteaForge()
	if g == nil {
		t.Skip(why)
	}
	gitea := g.(*giteaForge)

	// number of the open pull request of the change at position i of the local stack.
	number := func(s *stack, i int) string {
		s.t.Helper()
		prs, err := gitea.PullRequestsForHead(context.Background(), s.local()[i].branch)
		require.NoError(s.t, err)
		require.NotEmpty(s.t, prs)
		return prs[0].Number
	}

	scenarios := []struct {
		name    string
		commits int
		disturb func(s *stack)
	}{
		{"nothing changed", 3, func(s *stack) {}},
		{"amend the only commit", 1, func(s *stack) { s.edit(amendAt(0, "x.txt")) }},
		{"amend the bottom commit", 3, func(s *stack) { s.edit(amendAt(0, "x.txt")) }},
		{"amend the middle commit", 3, func(s *stack) { s.edit(amendAt(1, "x.txt")) }},
		{"amend the top commit", 3, func(s *stack) { s.edit(amendAt(2, "x.txt")) }},
		{"add a commit on top", 2, func(s *stack) { s.commitFile("on-top") }},
		{"insert a commit at the bottom", 2, func(s *stack) {
			s.commitFile("inserted")
			s.edit(func(todo []string) []string { return []string{todo[2], todo[0], todo[1]} })
		}},
		{"insert a commit in the middle", 2, func(s *stack) {
			s.commitFile("inserted")
			s.edit(func(todo []string) []string { return []string{todo[0], todo[2], todo[1]} })
		}},
		{"drop the bottom commit", 3, func(s *stack) {
			s.edit(func(todo []string) []string { return todo[1:] })
		}},
		{"drop the middle commit", 3, func(s *stack) {
			s.edit(func(todo []string) []string { return []string{todo[0], todo[2]} })
		}},
		{"squash the middle commit into the bottom one", 3, func(s *stack) {
			s.edit(func(todo []string) []string {
				return []string{todo[0], strings.Replace(todo[1], "pick", "fixup", 1), todo[2]}
			})
		}},
		{"squash the top commit into the middle one", 3, func(s *stack) {
			s.edit(func(todo []string) []string {
				return []string{todo[0], todo[1], strings.Replace(todo[2], "pick", "fixup", 1)}
			})
		}},
		{"merge the bottom change", 3, func(s *stack) { s.merge(gitea, number(s, 0), false) }},
		{"merge the bottom change and delete its branch", 3, func(s *stack) { s.merge(gitea, number(s, 0), true) }},
		{"merge the bottom change then amend the next", 3, func(s *stack) {
			s.merge(gitea, number(s, 0), true)
			s.edit(amendAt(1, "x.txt"))
		}},
		{"merge the whole stack but the top", 3, func(s *stack) {
			first, second := number(s, 0), number(s, 1)
			s.merge(gitea, first, true)
			_, err := s.review("between merges")
			require.NoError(s.t, err)
			s.merge(gitea, second, true)
		}},
		{"the default branch moves", 2, func(s *stack) {
			other := newStack(s.t, gitea, 1)
			_, err := other.review("unrelated")
			require.NoError(s.t, err)
			other.merge(gitea, number(other, 0), true)
		}},
	}

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			s := newStack(t, gitea, scenario.commits)
			_, err := s.review("before")
			require.NoError(t, err)
			s.assertStackPublished(gitea)

			scenario.disturb(s)
			_, err = s.review("after")
			require.NoError(t, err)
			s.assertStackPublished(gitea)

			// A second review of the same thing must neither fail nor undo the first.
			_, err = s.review("again")
			require.NoError(t, err)
			s.assertStackPublished(gitea)
		})
	}
}
