//go:build e2e

package e2e

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// authMode is how maiao is given a credential in a test.
type authMode string

const (
	// authNetrc is the fixture's original way: a .netrc, over HTTPS. Every other test
	// uses it, because it needs nothing but the token.
	authNetrc authMode = "netrc"
	// authToken gives the token only through the provider's environment variable,
	// which is the first source maiao reads, and pushes over HTTPS.
	authToken authMode = "api-token"
	// authSSH pushes over SSH with a private key and nothing else on the machine, and
	// gives the token through the environment for the API, which an SSH remote still
	// needs.
	authSSH authMode = "ssh-key"
)

// authForge is a forge that can be driven in every authMode.
type authForge interface {
	forge
	// TokenEnv is the environment maiao reads the API token from, for this provider.
	TokenEnv() []string
	// SSHURL is the remote that the SSH key authenticates.
	SSHURL() string
}

// Configuration for the authentication tests. Each provider is skipped, or failed when
// MAIAO_TEST_REQUIRE_ALL=1 (which CI sets), unless its token is set; the SSH subtests
// also need MAIAO_TEST_SSH_PRIVATE_KEY, a private key registered on every forge.
//
//	GITLAB_TOKEN, CODEBERG_TOKEN, GITEA_TOKEN, BITBUCKET_TOKEN
//	BITBUCKET_USERNAME   defaults to x-token-auth, the user of a repository access token
//	MAIAO_TEST_SSH_PRIVATE_KEY
//
// Where the throwaway repositories live defaults to a `maiao-tests` repository of the
// account `maiao` on each forge, and each can be moved:
//
//	MAIAO_TEST_GITLAB_REPO, MAIAO_TEST_CODEBERG_REPO, MAIAO_TEST_GITEA_REPO,
//	MAIAO_TEST_BITBUCKET_REPO                 owner/repo
//	MAIAO_TEST_GITEA_URL                      defaults to https://gitea.com
const (
	sshKeyVariable = "MAIAO_TEST_SSH_PRIVATE_KEY"
	requireAll     = "MAIAO_TEST_REQUIRE_ALL"
)

type authProvider struct {
	name     string
	tokenVar string
	repoVar  string
	defRepo  string
	newForge func(repo, token string) (authForge, error)
	// noHTTPS, when set, is why the api-token mode cannot push over HTTPS here, and the
	// mode is skipped with it. The API token is still exercised by the ssh-key mode,
	// which needs it for the API as well.
	noHTTPS string
}

var authProviders = []authProvider{
	{name: "gitlab", tokenVar: "GITLAB_TOKEN", repoVar: "MAIAO_TEST_GITLAB_REPO", defRepo: "maiao/maiao-tests",
		newForge: func(repo, token string) (authForge, error) { return newGitLabForge(repo, token), nil }},
	{name: "codeberg", tokenVar: "CODEBERG_TOKEN", repoVar: "MAIAO_TEST_CODEBERG_REPO", defRepo: "maiao/maiao-tests",
		newForge: func(repo, token string) (authForge, error) {
			return newGiteaFamilyForge("forgejo", "https://codeberg.org", repo, token, "FORGEJO_TOKEN")
		}},
	{name: "gitea", tokenVar: "GITEA_TOKEN", repoVar: "MAIAO_TEST_GITEA_REPO", defRepo: "maiao/maiao-tests",
		newForge: func(repo, token string) (authForge, error) {
			base := env("MAIAO_TEST_GITEA_URL")
			if base == "" {
				base = "https://gitea.com"
			}
			return newGiteaFamilyForge("gitea", base, repo, token, "GITEA_TOKEN")
		}},
	{name: "bitbucket", tokenVar: "BITBUCKET_TOKEN", repoVar: "MAIAO_TEST_BITBUCKET_REPO", defRepo: "maiao/maiao-tests",
		newForge: func(repo, token string) (authForge, error) { return newBitbucketForge(repo, token), nil },
		noHTTPS: "an Atlassian API token authenticates the API as the account's e-mail but git over " +
			"HTTPS as another user name, and maiao sends one credential for both: " +
			"docs/providers.md says to use an SSH remote, which the ssh-key case does"},
}

// TestReviewAuthenticatesWith opens one pull request on every provider, once per way of
// authenticating, and reads it back with a client of the test's own.
//
// What it proves is the credential path rather than the stacking logic, which the other
// tests cover on two forges: that a token in the provider's environment variable
// reaches both the API and an HTTPS push, and that an SSH key alone authenticates the
// push of a remote that carries no credential.
func TestReviewAuthenticatesWith(t *testing.T) {
	for _, p := range authProviders {
		for _, mode := range []authMode{authToken, authSSH} {
			t.Run(p.name+"/"+string(mode), func(t *testing.T) {
				if mode == authToken && p.noHTTPS != "" {
					t.Skip(p.noHTTPS)
				}
				f := p.forge(t, mode)
				s := newStackWith(t, f, 1, mode)

				result, err := s.review(string(mode))
				require.NoError(t, err, "the review must authenticate and open the pull request")
				require.Len(t, result.Changes, 1)
				assert.NotEmpty(t, result.Changes[0].URL, "the review reports where the pull request is")

				pr := s.only(0)
				assert.Equal(t, "open", pr.State)
				assert.False(t, pr.Merged)
				assert.Equal(t, s.defaultBranch, pr.Base)

				// A second review must find the pull request again with the same
				// credential, not open another: that is the read half of the API.
				_, err = s.review(string(mode) + " again")
				require.NoError(t, err)
				assert.Equal(t, pr.Number, s.only(0).Number)
			})
		}
	}
}

// forge builds the provider's forge, or skips the test when it is not configured.
func (p authProvider) forge(t *testing.T, mode authMode) authForge {
	t.Helper()
	unavailable := func(format string, args ...any) {
		t.Helper()
		if env(requireAll) == "1" {
			t.Fatalf(format, args...)
		}
		t.Skipf(format, args...)
	}

	token := env(p.tokenVar)
	if token == "" {
		unavailable("%s is not set", p.tokenVar)
	}
	if mode == authSSH && env(sshKeyVariable) == "" {
		unavailable("%s is not set", sshKeyVariable)
	}
	repo := env(p.repoVar)
	if repo == "" {
		repo = p.defRepo
	}
	f, err := p.newForge(repo, token)
	require.NoError(t, err, "the %s token must be accepted by the forge's own API", p.name)
	return f
}

// setUpSSH leaves the private key and an ssh configuration in the test's HOME and
// returns the environment that makes every ssh in the fixture use them alone.
func (s *stack) setUpSSH(a authForge) []string {
	s.t.Helper()
	sshDir := filepath.Join(s.home, ".ssh")
	require.NoError(s.t, os.MkdirAll(sshDir, 0o700))

	key := strings.ReplaceAll(env(sshKeyVariable), "\r\n", "\n") + "\n"
	keyPath := filepath.Join(sshDir, "id_maiao_test")
	require.NoError(s.t, os.WriteFile(keyPath, []byte(key), 0o600))

	// Only the two options maiao's SSH library understands: it ignores the whole file
	// when it meets one it does not (docs/providers.md).
	config := fmt.Sprintf("Host *\n  IdentityFile %s\n  IdentitiesOnly yes\n", keyPath)
	require.NoError(s.t, os.WriteFile(filepath.Join(sshDir, "config"), []byte(config), 0o600))

	// Every key type the host offers, as docs/providers.md advises for a machine with
	// no terminal. Recording only the one the git CLI negotiates first leaves maiao's
	// SSH library, which can negotiate another, reporting a key mismatch.
	knownHosts := filepath.Join(sshDir, "known_hosts")
	host := strings.TrimPrefix(a.SSHURL(), "git@")
	host, _, _ = strings.Cut(host, ":")
	var scanned []byte
	s.retry("ssh-keyscan "+host, func() error {
		out, err := exec.Command("ssh-keyscan", "-T", "15", host).Output()
		if err == nil && len(out) == 0 {
			err = fmt.Errorf("no host key found")
		}
		scanned = out
		return err
	})
	require.NoError(s.t, os.WriteFile(knownHosts, scanned, 0o600))

	return []string{
		// The git CLI does the clone. -F /dev/null keeps the machine's own ssh
		// configuration, and so its keys, out; accept-new records the host on the first
		// connection, which maiao's own SSH then finds in the same file.
		fmt.Sprintf("GIT_SSH_COMMAND=ssh -F /dev/null -i %s -o IdentitiesOnly=yes "+
			"-o StrictHostKeyChecking=accept-new -o UserKnownHostsFile=%s", keyPath, knownHosts),
		"SSH_AUTH_SOCK=",
		"MAIAO_TRUST_NEW_SSH_HOSTS=1",
	}
}

// retry runs op up to three times, a few seconds apart, and fails the test with the
// last error. It is for the calls these tests make to a public forge before maiao is
// involved (a clone, a key scan), which answer a transient 5xx often enough to fail a
// run whose subject, authentication, was never reached. maiao's own calls are not
// retried: a failure there is what is being tested.
func (s *stack) retry(what string, op func() error) {
	s.t.Helper()
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		if err = op(); err == nil {
			return
		}
		s.logf("%s, attempt %d: %v", what, attempt, err)
		time.Sleep(time.Duration(attempt) * 3 * time.Second)
	}
	s.fatalf("%s: %v", what, err)
}

// clone clones with the same retry, redacting the credential a failure would print.
func (s *stack) clone(dir, from string) {
	s.t.Helper()
	s.retry("git clone", func() error {
		cmd := exec.Command("git", "clone", "--quiet", from, s.dir)
		cmd.Dir = dir
		cmd.Env = s.env()
		if out, err := cmd.CombinedOutput(); err != nil {
			_ = os.RemoveAll(s.dir)
			return fmt.Errorf("%w: %s", err, strings.TrimSpace(s.redact(string(out))))
		}
		return nil
	})
}

// newGiteaFamilyForge builds the Gitea or Forgejo forge for base. The token is taken to
// belong to the account that owns the repository, which is what basic authentication
// and the fixture's clone URL need as a user name. It is not looked up with GET /user,
// because a token limited to write:repository, as these are, is refused there.
func newGiteaFamilyForge(name, base, repo, token, tokenVar string) (authForge, error) {
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" {
		return nil, fmt.Errorf("%q is not a URL", base)
	}
	owner, repoName, ok := strings.Cut(repo, "/")
	if !ok {
		return nil, fmt.Errorf("%q is not owner/repo", repo)
	}
	f := &giteaForge{
		name:    name,
		apiBase: strings.TrimSuffix(base, "/") + "/api/v1",
		host:    parsed.Host,
		slug:    repo, owner: owner, repo: repoName, token: token,
		user:     owner,
		tokenVar: tokenVar,
	}
	return f, nil
}

func (g *giteaForge) TokenEnv() []string { return []string{g.tokenVar + "=" + g.token} }
func (g *giteaForge) SSHURL() string     { return "git@" + g.host + ":" + g.slug + ".git" }
