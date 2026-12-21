package maiao

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/transport"

	lgit "github.com/runetes/maiao/pkg/git"
)

// push sends opts to the remote. Over SSH it is `git push`, otherwise go-git's.
//
// git reports a push successful before it runs post-receive, which is where a
// forge records the branches pushed, and a forge ties the process serving the
// push to the SSH session. go-git closes the session as soon as it has read that
// report, so a forge such as Gitea kills the hook and the branch is in git and
// unknown to the forge. git waits for the server to end, and so does the ssh it
// runs: nothing here connects to the server, reads known_hosts or dials a proxy.
//
// The credentials of opts are not used over SSH: ssh finds the keys, the agent and
// the configuration of the host the way it does for git.
func push(repo lgit.Repository, opts *git.PushOptions) error {
	name := opts.RemoteName
	if name == "" {
		name = git.DefaultRemoteName
	}
	if !isSSHRemote(repo, name) {
		return repo.Push(opts)
	}
	wt, err := repo.Worktree()
	if err != nil {
		return err
	}
	return gitPush(wt.Filesystem.Root(), name, opts)
}

func isSSHRemote(repo lgit.Repository, name string) bool {
	remote, err := repo.Remote(name)
	if err != nil || len(remote.Config().URLs) == 0 {
		return false
	}
	ep, err := transport.NewEndpoint(remote.Config().URLs[0])
	return err == nil && ep.Protocol == "ssh"
}

// gitPush runs `git push` in root. A ref listed in RequireRemoteRefs is only moved
// when it is at the commit given, as with go-git.
func gitPush(root, remote string, opts *git.PushOptions) error {
	args := []string{"-C", root, "push", "--quiet"}
	leased := map[string]bool{}
	for _, required := range opts.RequireRemoteRefs {
		sha, ref, ok := strings.Cut(required.String(), ":")
		if !ok {
			return fmt.Errorf("pushing: %q is not a commit and a ref", required)
		}
		args = append(args, "--force-with-lease="+ref+":"+sha)
		leased[ref] = true
	}
	args = append(args, remote)
	for _, spec := range opts.RefSpecs {
		// A plain --force would override the leases, so only the refs with none are forced.
		_, dst, _ := strings.Cut(spec.String(), ":")
		if opts.Force && !leased[dst] {
			args = append(args, "+"+spec.String())
		} else {
			args = append(args, spec.String())
		}
	}
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("git push: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
