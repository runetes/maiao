package maiao

// A forge ties the process serving a push to the SSH session: git reports the
// push successful before it runs post-receive, so a client which hangs up on
// reading that report has the forge kill the work which records the push. These
// tests send a review to a server which tells whether that work got to finish.

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/runetes/maiao/pkg/api"
	mssh "github.com/runetes/maiao/pkg/ssh"
	"github.com/runetes/maiao/pkg/testutil"
	"github.com/runetes/maiao/pkg/testutil/sshtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// hookRuntime stands for the time post-receive takes to run. A client which
// closes on the report does so within milliseconds, so well inside it.
const hookRuntime = time.Second

const (
	hookCompleted = "post-receive completed"
	hookAbandoned = "post-receive abandoned: the client closed the session before the server ended it"
)

// reviewOverSSH sends a one-change review to remoteURL, which a server set up
// beforehand answers.
func reviewOverSSH(t *testing.T, remoteURL string) (*Result, error) {
	t.Helper()
	dir := testutil.InitRepo(t)
	base := testutil.CmdOutput(t, "git", "-C", dir, "rev-parse", "HEAD")
	head := testutil.CommitFile(t, dir, "change", "content", "change\n\nChange-Id: I111")
	testutil.Cmd(t, "git", "-C", dir, "config", "maiao.provider", "gitea")
	// A push over SSH needs no token, and the developer's keyring is not the
	// test's to open.
	testutil.Cmd(t, "git", "-C", dir, "config", "maiao.keyring", "disabled")
	testutil.Cmd(t, "git", "-C", dir, "remote", "add", "origin", remoteURL)
	repo, err := git.PlainOpen(dir)
	require.NoError(t, err)
	withPullRequester(t, &testAPI{
		EnsureFunc: func(_ context.Context, opts api.PullRequestOptions) (*api.PullRequest, bool, error) {
			return &api.PullRequest{ID: "1", URL: "https://example.com/1", Base: opts.Base}, true, nil
		},
		UpdateFunc: func(_ context.Context, pr *api.PullRequest, _ api.PullRequestOptions) (*api.PullRequest, error) {
			return pr, nil
		},
	})
	return sendPrs(context.Background(), repo, ReviewOptions{Remote: "origin", Branch: "main", RepoPath: dir},
		plumbing.NewHash(base), plumbing.NewHash(head))
}

func hookOutcome(t *testing.T, outcome <-chan string) string {
	t.Helper()
	select {
	case o := <-outcome:
		return o
	case <-time.After(30 * time.Second):
		t.Fatal("the server never ran post-receive")
		return ""
	}
}

// maiao's transport has its own connection, whose failures have to reach the host
// key handling as go-git's did.
func TestAFailureToConnectOverSSHIsStillOfferedAHostKeyFix(t *testing.T) {
	server := sshtest.New(t, func(s *sshtest.Session) {
		if !assert.NoError(t, s.Advertise(capability.ReportStatus)) {
			return
		}
		req, err := s.ReadPush()
		if assert.NoError(t, err) && assert.NoError(t, sshtest.Report(s, req, nil)) {
			s.Exit(0)
		}
	})
	home := server.IsolateHome(t)
	knownHosts := filepath.Join(home, ".ssh", "known_hosts")
	require.NoError(t, os.WriteFile(knownHosts, nil, 0600))
	previous := fixHostKey
	t.Cleanup(func() { fixHostKey = previous })
	offered := []error{}
	fixHostKey = func(err error, _ string) error {
		offered = append(offered, err)
		return os.WriteFile(knownHosts, []byte(server.KnownHostsLine(server.HostKey())), 0600)
	}

	_, err := reviewOverSSH(t, server.URL("owner/repo.git"))

	require.NoError(t, err, "the push is retried once the key is recorded")
	require.Len(t, offered, 1)
	_, mismatch, ok := mssh.IsKnownHostsError(offered[0])
	assert.True(t, ok, "not a host key error: %v", offered[0])
	assert.False(t, mismatch)
}

func TestPushLetsTheServerFinishAfterReportingSuccess(t *testing.T) {
	outcome := make(chan string, 1)
	server := sshtest.New(t, func(s *sshtest.Session) {
		if !assert.NoError(t, s.Advertise(capability.ReportStatus)) {
			return
		}
		req, err := s.ReadPush()
		if !assert.NoError(t, err) {
			return
		}
		if !assert.NoError(t, sshtest.Report(s, req, nil)) {
			return
		}
		select {
		case <-s.Closed:
			outcome <- hookAbandoned
		case <-time.After(hookRuntime):
			outcome <- hookCompleted
			s.Exit(0)
		}
	})
	server.IsolateHome(t)

	_, err := reviewOverSSH(t, server.URL("owner/repo.git"))

	require.NoError(t, err)
	assert.Equal(t, hookCompleted, hookOutcome(t, outcome))
}
