package maiao

import (
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/stretchr/testify/require"

	"github.com/runetes/maiao/pkg/credentials"
	"github.com/runetes/maiao/pkg/testutil"
)

// staticCredentials answers every host with one user and password.
type staticCredentials struct{ user, password string }

func (s staticCredentials) CredentialForHost(string) (*credentials.Credentials, error) {
	return &credentials.Credentials{Username: s.user, Password: s.password}, nil
}

// httpRemote serves a bare repository through git http-backend behind basic
// authentication. Its post-receive hook takes a while and then leaves a marker.
type httpRemote struct {
	clone  string
	bare   string
	marker string
	url    string
}

func newHTTPRemote(t *testing.T) httpRemote {
	t.Helper()
	testutil.IsolateHome(t)
	dir := t.TempDir()
	bare := filepath.Join(dir, "remote.git")
	testutil.Cmd(t, "git", "init", "--bare", "-q", bare)
	testutil.Cmd(t, "git", "-C", bare, "config", "http.receivepack", "true")
	marker := filepath.Join(dir, "post-receive-done")
	hook := "#!/bin/sh\nsleep 1\ntouch " + marker + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(bare, "hooks", "post-receive"), []byte(hook), 0o700))

	backend := &cgi.Handler{
		Path: filepath.Join(strings.TrimSpace(testutil.CmdOutput(t, "git", "--exec-path")), "git-http-backend"),
		Env:  []string{"GIT_PROJECT_ROOT=" + dir, "GIT_HTTP_EXPORT_ALL=1"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, ok := r.BasicAuth(); !ok || user != "me" || password != "secret" {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	clone := testutil.InitRepo(t)
	url := server.URL + "/remote.git"
	testutil.Cmd(t, "git", "-C", clone, "remote", "add", "origin", url)
	return httpRemote{clone: clone, bare: bare, marker: marker, url: url}
}

func (r httpRemote) options(t *testing.T, sha, password string) *git.PushOptions {
	t.Helper()
	ep, err := transport.NewEndpoint(r.url)
	require.NoError(t, err)
	return &git.PushOptions{
		RemoteName: "origin",
		RefSpecs:   []config.RefSpec{config.RefSpec(sha + ":refs/heads/feature")},
		Auth:       &credentials.GitAuth{Endpoint: ep, Credentials: staticCredentials{user: "me", password: password}},
		Force:      true,
	}
}

// The push waits for the server to end the response, which git does and a client
// that stops reading at the report does not. No forge has been seen losing an HTTP
// push this way; this keeps the guarantee the SSH push has.
func TestAnHTTPPushWaitsForPostReceive(t *testing.T) {
	r := newHTTPRemote(t)
	sha := testutil.CommitFile(t, r.clone, "a.txt", "a", "a change")
	repo, err := git.PlainOpen(r.clone)
	require.NoError(t, err)

	require.NoError(t, push(repo, r.options(t, sha, "secret")))

	require.FileExists(t, r.marker, "the push returned before the server ran post-receive")
	require.Equal(t, sha, testutil.CmdOutput(t, "git", "-C", r.bare, "rev-parse", "refs/heads/feature"))
}

func TestAnHTTPPushSendsTheCredentialsOfTheReview(t *testing.T) {
	r := newHTTPRemote(t)
	sha := testutil.CommitFile(t, r.clone, "a.txt", "a", "a change")
	repo, err := git.PlainOpen(r.clone)
	require.NoError(t, err)

	require.Error(t, push(repo, r.options(t, sha, "wrong")))

	require.NoFileExists(t, r.marker)
}
