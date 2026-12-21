package maiao

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/stretchr/testify/require"

	"github.com/runetes/maiao/pkg/testutil"
)

// fakeSSH stands in for the ssh git runs: it skips the options and the host and
// runs the remote command locally, as a server whose sessions end with the command.
const fakeSSH = `#!/bin/sh
while [ "$1" = "-o" ] || [ "$1" = "-p" ] || [ "$1" = "-l" ]; do shift 2; done
shift
exec sh -c "$1"
`

// sshRemote is a clone whose origin is an ssh URL, served by a bare repository
// whose post-receive hook takes a while and then leaves a marker.
type sshRemote struct {
	clone  string
	bare   string
	marker string
}

func newSSHRemote(t *testing.T) sshRemote {
	t.Helper()
	testutil.IsolateHome(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "ssh")
	require.NoError(t, os.WriteFile(script, []byte(fakeSSH), 0o700))
	t.Setenv("GIT_SSH_COMMAND", script)

	bare := filepath.Join(dir, "remote.git")
	testutil.Cmd(t, "git", "init", "--bare", "-q", bare)
	marker := filepath.Join(dir, "post-receive-done")
	hook := "#!/bin/sh\nsleep 1\ntouch " + marker + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(bare, "hooks", "post-receive"), []byte(hook), 0o700))

	clone := testutil.InitRepo(t)
	testutil.Cmd(t, "git", "-C", clone, "remote", "add", "origin", "ssh://git@forge.invalid"+bare)
	return sshRemote{clone: clone, bare: bare, marker: marker}
}

func TestAnSSHPushWaitsForPostReceive(t *testing.T) {
	r := newSSHRemote(t)
	sha := testutil.CommitFile(t, r.clone, "a.txt", "a", "a change")
	repo, err := git.PlainOpen(r.clone)
	require.NoError(t, err)

	err = push(repo, &git.PushOptions{
		RemoteName: "origin",
		RefSpecs:   []config.RefSpec{config.RefSpec(sha + ":refs/heads/feature")},
		Force:      true,
	})

	require.NoError(t, err)
	require.FileExists(t, r.marker, "the push returned before the server ran post-receive")
	require.Equal(t, sha, testutil.CmdOutput(t, "git", "-C", r.bare, "rev-parse", "refs/heads/feature"))
}

func TestAnSSHPushOnlyMovesARefWhereItWasExpected(t *testing.T) {
	r := newSSHRemote(t)
	first := testutil.CommitFile(t, r.clone, "a.txt", "a", "first")
	second := testutil.CommitFile(t, r.clone, "a.txt", "b", "second")
	repo, err := git.PlainOpen(r.clone)
	require.NoError(t, err)
	opts := func(sha, expected string) *git.PushOptions {
		return &git.PushOptions{
			RemoteName:        "origin",
			RefSpecs:          []config.RefSpec{config.RefSpec(sha + ":refs/heads/feature")},
			RequireRemoteRefs: []config.RefSpec{config.RefSpec(expected + ":refs/heads/feature")},
			Force:             true,
		}
	}
	require.NoError(t, push(repo, &git.PushOptions{
		RemoteName: "origin",
		RefSpecs:   []config.RefSpec{config.RefSpec(first + ":refs/heads/feature")},
	}))

	err = push(repo, opts(second, second))
	require.Error(t, err, "the branch is at %s, not %s", first, second)
	require.Equal(t, first, testutil.CmdOutput(t, "git", "-C", r.bare, "rev-parse", "refs/heads/feature"))

	require.NoError(t, push(repo, opts(second, first)))
	require.Equal(t, second, testutil.CmdOutput(t, "git", "-C", r.bare, "rev-parse", "refs/heads/feature"))
}

func TestAPushOfWhatTheRemoteHasIsNotAnError(t *testing.T) {
	r := newSSHRemote(t)
	sha := testutil.CommitFile(t, r.clone, "a.txt", "a", "a change")
	repo, err := git.PlainOpen(r.clone)
	require.NoError(t, err)
	o := &git.PushOptions{RemoteName: "origin", RefSpecs: []config.RefSpec{config.RefSpec(sha + ":refs/heads/feature")}, Force: true}
	require.NoError(t, push(repo, o))
	require.NoError(t, push(repo, o))
}
