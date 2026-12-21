package maiao

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/runetes/maiao/pkg/credentials"
	lgit "github.com/runetes/maiao/pkg/git"
)

// push sends opts to the remote. Over SSH and HTTP(S) it is `git push`, otherwise
// go-git's.
//
// git reports a push successful before it runs post-receive, which is where a
// forge records the branches pushed, and a forge ties the process serving the
// push to the connection. go-git stops reading as soon as it has decoded that
// report, and over SSH closes the session and the connection, so a forge such as
// Gitea kills the hook and the branch is in git and unknown to the forge. git
// waits for the server to end, and so does the ssh it runs: nothing here connects
// to the server, reads known_hosts, dials a proxy or sets up TLS.
//
// Over SSH the credentials of opts are not used: ssh finds the keys, the agent and
// the configuration of the host the way it does for git. Over HTTP(S) git is
// given the credential of opts, through a helper which reads it from the
// environment of that one command, and go-git pushes when there is none.
func push(repo lgit.Repository, opts *git.PushOptions) error {
	name := opts.RemoteName
	if name == "" {
		name = git.DefaultRemoteName
	}
	ep := remoteEndpoint(repo, name)
	if ep == nil {
		return repo.Push(opts)
	}
	var config []string
	var env []string
	switch ep.Protocol {
	case "ssh":
	case "http", "https":
		creds := httpCredentials(opts, ep)
		if creds == nil {
			return repo.Push(opts)
		}
		config = []string{
			"credential.helper=",
			`credential.helper=!f() { echo "username=$MAIAO_PUSH_USERNAME"; echo "password=$MAIAO_PUSH_PASSWORD"; }; f`,
		}
		env = []string{
			"MAIAO_PUSH_USERNAME=" + creds.Username,
			"MAIAO_PUSH_PASSWORD=" + creds.Password,
			"GIT_TERMINAL_PROMPT=0",
		}
	default:
		return repo.Push(opts)
	}
	wt, err := repo.Worktree()
	if err != nil {
		return err
	}
	return gitPush(wt.Filesystem.Root(), name, opts, config, env)
}

func remoteEndpoint(repo lgit.Repository, name string) *transport.Endpoint {
	remote, err := repo.Remote(name)
	if err != nil || len(remote.Config().URLs) == 0 {
		return nil
	}
	ep, err := transport.NewEndpoint(remote.Config().URLs[0])
	if err != nil {
		return nil
	}
	return ep
}

// httpCredentials is what go-git would send to the remote, or nil when the review
// has none for it.
func httpCredentials(opts *git.PushOptions, ep *transport.Endpoint) *credentials.Credentials {
	auth, ok := opts.Auth.(*credentials.GitAuth)
	if !ok || auth.Credentials == nil {
		return nil
	}
	host := ep.Host
	if ep.Port != 0 {
		host = net.JoinHostPort(ep.Host, strconv.Itoa(ep.Port))
	}
	creds, err := auth.Credentials.CredentialForHost(host)
	if err != nil || creds == nil {
		return nil
	}
	return creds
}

// gitPush runs `git push` in root, with the git configuration config ("key=value")
// and the environment env added. A ref listed in RequireRemoteRefs is only moved
// when it is at the commit given, as with go-git.
func gitPush(root, remote string, opts *git.PushOptions, config, env []string) error {
	args := []string{"-C", root}
	for _, c := range config {
		args = append(args, "-c", c)
	}
	args = append(args, "push", "--quiet")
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
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git push: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
