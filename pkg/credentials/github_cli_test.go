package credentials

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/runetes/maiao/pkg/log"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGitHubCLIUsesCurrentTokenForHost(t *testing.T) {
	previous := run
	t.Cleanup(func() { run = previous })

	for _, tt := range []struct{ host, loginHost string }{
		{"api.github.com", "github.com"},
		{"github.com", "github.com"},
		{"github.example.com", "github.example.com"},
	} {
		t.Run(tt.host, func(t *testing.T) {
			token := "first-token"
			run = func(opts runOpts) (string, error) {
				assert.Equal(t, "gh", opts.path)
				assert.Equal(t, []string{"auth", "token", "--hostname", tt.loginHost}, opts.args)
				return token + "\r\n", nil
			}

			getter := &GitHubCLI{}
			for _, current := range []string{"first-token", "new-token"} {
				token = current
				creds, err := getter.CredentialForHost(tt.host)
				require.NoError(t, err)
				assert.Equal(t, &Credentials{Username: "x-access-token", Password: current}, creds)
			}
		})
	}
}

func TestGitHubCLILogsOutcomeWithoutToken(t *testing.T) {
	previousRun := run
	previousOut, previousLevel := log.Logger.Out, log.Logger.GetLevel()
	t.Cleanup(func() {
		run = previousRun
		log.Logger.SetOutput(previousOut)
		log.Logger.SetLevel(previousLevel)
	})

	logs := &bytes.Buffer{}
	log.Logger.SetOutput(logs)
	log.Logger.SetLevel(logrus.DebugLevel)

	const token = "github-token-not-for-logs"
	run = func(runOpts) (string, error) { return token, nil }
	getter := &GitHubCLI{}
	_, err := getter.CredentialForHost("api.github.com")
	require.NoError(t, err)
	assert.Contains(t, logs.String(), "running gh auth token")
	assert.Contains(t, logs.String(), "host=github.com")
	assert.Contains(t, logs.String(), "using GitHub CLI token")
	assert.NotContains(t, logs.String(), token)

	logs.Reset()
	run = func(runOpts) (string, error) { return token, errors.New("exit status 1") }
	_, err = getter.CredentialForHost("github.com")
	require.Error(t, err)
	assert.Contains(t, logs.String(), "gh auth token failed; trying next credential source")
	assert.Contains(t, logs.String(), "exit status 1")
	assert.NotContains(t, logs.String(), token)
}

func TestGitHubCLICredentialPrecedence(t *testing.T) {
	withGitConfig(t, "disabled\n", nil)
	previous := run
	t.Cleanup(func() { run = previous })
	home := t.TempDir()
	t.Setenv("HOME", home)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".netrc"), []byte(
		"machine api.github.com login netrc-user password netrc-token\n",
	), 0o600))

	for _, tt := range []struct {
		name, provider, env, stdout string
		runErr                      error
		want                        string
		calls                       int
	}{
		{name: "env wins", provider: "github", env: "env-token", want: "env-token"},
		{name: "gh wins over netrc", provider: "github", stdout: "gh-token", want: "gh-token", calls: 1},
		{name: "gh missing", provider: "github", runErr: exec.ErrNotFound, want: "netrc-token", calls: 1},
		{name: "gh not logged in", provider: "github", runErr: errors.New("exit status 1"), want: "netrc-token", calls: 1},
		{name: "gh output empty", provider: "github", stdout: " \n", want: "netrc-token", calls: 1},
		{name: "other forge skips gh", provider: "gitlab", want: "netrc-token"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GITHUB_TOKEN", tt.env)
			t.Setenv("GITLAB_TOKEN", "")
			calls := 0
			run = func(opts runOpts) (string, error) {
				assert.Equal(t, "gh", opts.path)
				calls++
				return tt.stdout, tt.runErr
			}
			getter := CredentialGetterForProvider(tt.provider)
			creds, err := getter.CredentialForHost("api.github.com")
			require.NoError(t, err)
			assert.Equal(t, tt.want, creds.Password)
			assert.Equal(t, tt.calls, calls)
		})
	}
}

func stubGitHubCLI(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("stub uses a POSIX shell")
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\n"+script), 0o700))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestGitHubCLIAuthenticatesHTTPS(t *testing.T) {
	stubGitHubCLI(t, `[ "$1 $2 $3 $4" = "auth token --hostname github.com" ] || exit 1
printf 'gh-token\n'`)
	withGitConfig(t, "disabled\n", nil)
	t.Setenv("GITHUB_TOKEN", "")

	req, err := http.NewRequest("GET", "https://github.com/owner/repo", nil)
	require.NoError(t, err)
	(&GitAuth{Credentials: CredentialGetterForProvider("github")}).SetAuth(req)
	username, password, ok := req.BasicAuth()
	require.True(t, ok)
	assert.Equal(t, "x-access-token", username)
	assert.Equal(t, "gh-token", password)
}

func TestGitHubCLITimeoutFallsBackToNetrc(t *testing.T) {
	stubGitHubCLI(t, "exec sleep 30\n")
	getter := &GitHubCLI{timeout: 100 * time.Millisecond}
	_, err := getter.CredentialForHost("github.com")
	require.ErrorIs(t, err, context.DeadlineExceeded)

	netrcPath := filepath.Join(t.TempDir(), ".netrc")
	require.NoError(t, os.WriteFile(netrcPath, []byte(
		"machine github.com login netrc-user password netrc-token\n",
	), 0o600))
	chain := ChainCredentialGetter{getter, &Netrc{Path: netrcPath}}
	creds, err := chain.CredentialForHost("github.com")
	require.NoError(t, err)
	assert.Equal(t, "netrc-token", creds.Password)
}
