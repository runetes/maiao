//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// checkout replaces the stack's clone with one of another shape, then puts a fresh
// stack on it. Agents and CI rarely work in a plain clone on a branch.
func (s *stack) checkout(shape func(s *stack)) {
	s.t.Helper()
	shape(s)
	s.changes = nil
	s.commitFile("A")
	s.commitFile("B")
}

func (s *stack) recloneWith(args ...string) {
	s.t.Helper()
	dir := filepath.Join(s.t.TempDir(), "clone")
	// --no-local, or git ignores --depth and --filter between local paths.
	s.git(append(append([]string{"clone", "--quiet"}, args...), s.forge.CloneURL(), dir)...)
	s.dir = dir
	s.git("remote", "set-url", "origin", s.forge.RemoteURL())
	s.git("config", "user.name", "maiao end-to-end test")
	s.git("config", "user.email", "maiao-e2e@example.invalid")
	s.git("config", "maiao.keyring", "disabled")
	for _, cfg := range s.forge.GitConfig() {
		s.git("config", cfg[0], cfg[1])
	}
	s.run(s.dir, maiaoBinary, "install")
}

func TestStackFromAnyCheckout(t *testing.T) {
	g, why := newGiteaForge()
	if g == nil {
		t.Skip(why)
	}
	gitea := g.(*giteaForge)

	shapes := []struct {
		name  string
		shape func(s *stack)
	}{
		{"linked worktree", func(s *stack) {
			dir := filepath.Join(s.t.TempDir(), "worktree")
			s.git("worktree", "add", "--quiet", "-b", "side", dir, "origin/"+s.defaultBranch)
			s.dir = dir
		}},
		{"detached worktree", func(s *stack) {
			dir := filepath.Join(s.t.TempDir(), "worktree")
			s.git("worktree", "add", "--quiet", "--detach", dir, "origin/"+s.defaultBranch)
			s.dir = dir
		}},
		{"detached HEAD", func(s *stack) {
			s.git("checkout", "--quiet", "--detach", "origin/"+s.defaultBranch)
		}},
		{"shallow clone", func(s *stack) { s.recloneWith("--depth", "1", "--no-local") }},
		{"blobless clone", func(s *stack) { s.recloneWith("--filter=blob:none", "--no-local") }},
		{"subdirectory", func(s *stack) {
			require.NoError(s.t, os.MkdirAll(filepath.Join(s.dir, "sub", "dir"), 0o755))
		}},
	}

	for _, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			s := newStack(t, gitea, 0)
			s.checkout(shape.shape)
			root := s.dir
			if shape.name == "subdirectory" {
				s.dir = filepath.Join(root, "sub", "dir")
			}

			_, err := s.review("before")
			require.NoError(t, err)
			s.assertStackPublished(gitea)

			// An amend answered in place, then a default branch that moved under the
			// stack: the second takes the rebase path.
			s.edit(amendAt(0, strings.TrimSpace(s.git("rev-parse", "--show-toplevel"))+"/x.txt"))
			_, err = s.review("amended")
			require.NoError(t, err)
			s.assertStackPublished(gitea)

			other := newStack(t, gitea, 1)
			_, err = other.review("unrelated")
			require.NoError(t, err)
			otherPRs := other.only(0)
			other.merge(gitea, otherPRs.Number, true)

			_, err = s.review("rebased")
			require.NoError(t, err)
			s.assertStackPublished(gitea)
			require.NotEmpty(t, s.local())
			require.Len(t, s.local(), 2, "the rebase keeps the stack")
		})
	}
}
