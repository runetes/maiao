package httptransport

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
	"github.com/runetes/maiao/pkg/testutil"
	"github.com/runetes/maiao/pkg/testutil/sshtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// afterReport is what a server does with a push it has just accepted.
type afterReport func(w http.ResponseWriter, r *http.Request)

// hookRuntime stands for the time post-receive takes to run, long beside the time
// a client which does not wait takes to return.
const hookRuntime = 500 * time.Millisecond

// postReceive is a server's work after a push, and whether it got done.
type postReceive struct{ done atomic.Bool }

func (p *postReceive) run(_ http.ResponseWriter, r *http.Request) {
	select {
	case <-r.Context().Done():
	case <-time.After(hookRuntime):
		p.done.Store(true)
	}
}

// receivePack serves one push: it advertises an empty repository, reports on what
// it is sent, refusing the references named in rejected, then runs then.
func receivePack(t *testing.T, rejected map[string]string, then afterReport) http.HandlerFunc {
	return reportingWith(t, func(w io.Writer, req *packp.ReferenceUpdateRequest) error {
		return sshtest.Report(w, req, rejected)
	}, then)
}

func reportingWith(t *testing.T, report func(io.Writer, *packp.ReferenceUpdateRequest) error, then afterReport) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			advertise(t, w)
			return
		}
		req := packp.NewReferenceUpdateRequest()
		if !assert.NoError(t, req.Decode(r.Body)) {
			return
		}
		// The server only notices a client leaving once it has read all it sent.
		if _, err := io.Copy(io.Discard, req.Packfile); !assert.NoError(t, err) {
			return
		}
		w.Header().Set("Content-Type", "application/x-git-receive-pack-result")
		if !assert.NoError(t, report(w, req)) {
			return
		}
		w.(http.Flusher).Flush()
		then(w, r)
	}
}

func advertise(t *testing.T, w http.ResponseWriter) {
	advertiseCapabilities(t, w, capability.ReportStatus)
}

func advertiseCapabilities(t *testing.T, w http.ResponseWriter, capabilities ...capability.Capability) {
	w.Header().Set("Content-Type", "application/x-git-receive-pack-advertisement")
	encoder := pktline.NewEncoder(w)
	assert.NoError(t, encoder.EncodeString("# service=git-receive-pack\n"))
	assert.NoError(t, encoder.Flush())
	refs := packp.NewAdvRefs()
	for _, c := range capabilities {
		assert.NoError(t, refs.Capabilities.Set(c))
	}
	assert.NoError(t, refs.Encode(w))
}

func serve(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

// install makes go-git use tr, as Install does for the default transport.
func install(t *testing.T, tr *Transport) {
	t.Helper()
	for _, protocol := range []string{"http", "https"} {
		previous := client.Protocols[protocol]
		client.InstallProtocol(protocol, tr)
		t.Cleanup(func() { client.InstallProtocol(protocol, previous) })
	}
}

// push pushes one new branch to url.
func push(t *testing.T, ctx context.Context, url string, options git.PushOptions) error {
	t.Helper()
	repo, err := git.PlainOpen(testutil.InitRepo(t))
	require.NoError(t, err)
	remote, err := repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{url}})
	require.NoError(t, err)
	options.RemoteName = "origin"
	head, err := repo.Head()
	require.NoError(t, err)
	options.RefSpecs = []config.RefSpec{config.RefSpec(head.Hash().String() + ":refs/heads/topic")}
	return remote.PushContext(ctx, &options)
}

// fetchableRepository serves a repository the way git does, to who gives auth,
// and returns the commit its branch is at.
func fetchableRepository(t *testing.T, auth *githttp.BasicAuth) (http.Handler, string) {
	t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	source := testutil.InitRepo(t)
	root := t.TempDir()
	testutil.Cmd(t, "git", "clone", "-q", "--bare", source, filepath.Join(root, "repo.git"))
	backend := &cgi.Handler{
		Path: gitPath,
		Args: []string{"http-backend"},
		Env:  []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"},
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, _ := r.BasicAuth(); user != auth.Username || password != auth.Password {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		backend.ServeHTTP(w, r)
	})
	return handler, testutil.CmdOutput(t, "git", "-C", source, "rev-parse", "HEAD")
}

// Installing the transport routes fetches through it too.
func TestFetchingStaysGoGits(t *testing.T) {
	for name, start := range map[string]func(http.Handler) *httptest.Server{
		"over HTTP":  httptest.NewServer,
		"over HTTPS": httptest.NewTLSServer,
	} {
		t.Run(name, func(t *testing.T) {
			install(t, &Transport{})
			auth := &githttp.BasicAuth{Username: "user", Password: "secret"}
			handler, head := fetchableRepository(t, auth)
			server := start(handler)
			t.Cleanup(server.Close)

			cloned, err := git.PlainClone(t.TempDir(), true, &git.CloneOptions{
				URL:             server.URL + "/repo.git",
				Auth:            auth,
				InsecureSkipTLS: true,
			})

			require.NoError(t, err)
			ref, err := cloned.Head()
			require.NoError(t, err)
			assert.Equal(t, head, ref.Hash().String())
		})
	}
}

// recordWarnings gives what the user is warned of during the test.
func recordWarnings(t *testing.T) *bytes.Buffer {
	t.Helper()
	recorded := &bytes.Buffer{}
	previous := warnings
	warnings = recorded
	t.Cleanup(func() { warnings = previous })
	return recorded
}

func TestAPushReturnsOnceTheServerEndsTheResponse(t *testing.T) {
	install(t, &Transport{})
	warned := recordWarnings(t)
	hook := &postReceive{}
	server := serve(t, receivePack(t, nil, hook.run))

	err := push(t, context.Background(), server.URL+"/repo.git", git.PushOptions{})

	require.NoError(t, err)
	assert.True(t, hook.done.Load(), "the push did not wait for the server")
	assert.Empty(t, warned.String())
}

func TestARefusedReferenceFailsThePushOnceTheServerIsDone(t *testing.T) {
	install(t, &Transport{})
	hook := &postReceive{}
	server := serve(t, receivePack(t, map[string]string{"refs/heads/topic": "protected branch"}, hook.run))

	err := push(t, context.Background(), server.URL+"/repo.git", git.PushOptions{})

	assert.ErrorContains(t, err, "protected branch")
	assert.True(t, hook.done.Load(), "the other references of the push have their own post-receive")
}

func TestAReportWhichCannotBeReadIsWaitedOnAndFailsThePush(t *testing.T) {
	install(t, &Transport{})
	hook := &postReceive{}
	server := serve(t, reportingWith(t, func(w io.Writer, _ *packp.ReferenceUpdateRequest) error {
		return pktline.NewEncoder(w).EncodeString("this is no report\n")
	}, hook.run))

	err := push(t, context.Background(), server.URL+"/repo.git", git.PushOptions{})

	assert.ErrorContains(t, err, "this is no report")
	assert.True(t, hook.done.Load())
}

// go-git makes nothing of an answer which is empty, not even an error.
func TestAnEmptyAnswerFailsAPushWhichAskedForAReport(t *testing.T) {
	install(t, &Transport{})
	warned := recordWarnings(t)
	server := serve(t, reportingWith(t, func(io.Writer, *packp.ReferenceUpdateRequest) error {
		return nil
	}, func(http.ResponseWriter, *http.Request) {}))

	err := push(t, context.Background(), server.URL+"/repo.git", git.PushOptions{})

	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
	assert.ErrorContains(t, err, "failed to read the report of the server")
	assert.Empty(t, warned.String())
}

func TestAnEmptyAnswerIsAllAServerWithoutReportsHasToSay(t *testing.T) {
	install(t, &Transport{})
	server := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			advertiseCapabilities(t, w, capability.OFSDelta)
			return
		}
		_, err := io.Copy(io.Discard, r.Body)
		assert.NoError(t, err)
	}))

	err := push(t, context.Background(), server.URL+"/repo.git", git.PushOptions{})

	assert.NoError(t, err)
}

func TestAServerWhichNeverEndsTheResponseDoesNotHoldThePush(t *testing.T) {
	install(t, &Transport{WaitTimeout: 100 * time.Millisecond})
	warned := recordWarnings(t)
	hungUp := make(chan struct{})
	server := serve(t, receivePack(t, nil, func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		close(hungUp)
	}))

	err := push(t, context.Background(), server.URL+"/repo.git", git.PushOptions{})

	require.NoError(t, err, "the references are updated")
	assert.Contains(t, warned.String(), "timed out waiting for the server to end the response after 100ms")
	select {
	case <-hungUp:
	case <-time.After(10 * time.Second):
		t.Fatal("the connection was not dropped")
	}
}

func TestAResponseCutShortAfterAReportIsAWarning(t *testing.T) {
	install(t, &Transport{})
	warned := recordWarnings(t)
	server := serve(t, receivePack(t, nil, func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))

	err := push(t, context.Background(), server.URL+"/repo.git", git.PushOptions{})

	require.NoError(t, err, "the references are updated")
	assert.Contains(t, warned.String(), "did not end it cleanly: unexpected EOF")
}

func TestCancellingAPushStopsWaitingForTheServer(t *testing.T) {
	// How long after its report the server has the push cancelled: long enough
	// for the report to have been read.
	const reportRead = 200 * time.Millisecond
	// A push which only gives up at the end of its wait returns the same error,
	// so it is how soon it returns which tells that cancelling stopped it.
	const waitTimeout, promptly = 30 * time.Second, 10 * time.Second
	for name, report := range map[string]func(io.Writer, *packp.ReferenceUpdateRequest) error{
		"before the report": func(io.Writer, *packp.ReferenceUpdateRequest) error { return nil },
		"after the report": func(w io.Writer, req *packp.ReferenceUpdateRequest) error {
			return sshtest.Report(w, req, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			install(t, &Transport{WaitTimeout: waitTimeout})
			warned := recordWarnings(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var cancelled atomic.Value
			server := serve(t, reportingWith(t, report, func(_ http.ResponseWriter, r *http.Request) {
				time.AfterFunc(reportRead, func() {
					cancelled.Store(time.Now())
					cancel()
				})
				<-r.Context().Done()
			}))

			err := push(t, ctx, server.URL+"/repo.git", git.PushOptions{})

			require.IsType(t, time.Time{}, cancelled.Load(), "the push returned before it was cancelled")
			assert.Less(t, time.Since(cancelled.Load().(time.Time)), promptly)
			assert.ErrorIs(t, err, context.Canceled)
			assert.Empty(t, warned.String())
		})
	}
}

func TestAPushAuthenticatesAsGoGitDoes(t *testing.T) {
	for name, tc := range map[string]struct {
		userInfo string
		auth     transport.AuthMethod
	}{
		"with the authentication given": {auth: &githttp.BasicAuth{Username: "user", Password: "secret"}},
		"with the one in the URL":       {userInfo: "user:secret@"},
	} {
		t.Run(name, func(t *testing.T) {
			install(t, &Transport{})
			accept := receivePack(t, nil, func(http.ResponseWriter, *http.Request) {})
			server := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if user, password, _ := r.BasicAuth(); user != "user" || password != "secret" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				accept(w, r)
			}))
			url := strings.Replace(server.URL, "://", "://"+tc.userInfo, 1)

			err := push(t, context.Background(), url+"/repo.git", git.PushOptions{Auth: tc.auth})

			require.NoError(t, err)
		})
	}
}

func TestAPushRefusedByTheServerKeepsGoGitsError(t *testing.T) {
	install(t, &Transport{})
	warned := recordWarnings(t)
	server := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			advertise(t, w)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))

	err := push(t, context.Background(), server.URL+"/repo.git", git.PushOptions{})

	assert.ErrorIs(t, err, transport.ErrAuthorizationFailed)
	assert.Empty(t, warned.String())
}

func TestAPushFollowsARedirectAndWaitsThere(t *testing.T) {
	install(t, &Transport{})
	hook := &postReceive{}
	accept := receivePack(t, nil, hook.run)
	server := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/old.git/"):
			http.Redirect(w, r, strings.Replace(r.URL.String(), "/old.git/", "/new.git/", 1), http.StatusTemporaryRedirect)
		default:
			accept(w, r)
		}
	}))

	err := push(t, context.Background(), server.URL+"/old.git", git.PushOptions{})

	require.NoError(t, err)
	assert.True(t, hook.done.Load())
}

func TestAPushKeepsTheTLSOptions(t *testing.T) {
	for name, options := range map[string]func(authority []byte) git.PushOptions{
		"no verification": func([]byte) git.PushOptions { return git.PushOptions{InsecureSkipTLS: true} },
		"an authority":    func(authority []byte) git.PushOptions { return git.PushOptions{CABundle: authority} },
	} {
		t.Run(name, func(t *testing.T) {
			install(t, &Transport{})
			hook := &postReceive{}
			server := httptest.NewTLSServer(receivePack(t, nil, hook.run))
			t.Cleanup(server.Close)
			authority := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})

			err := push(t, context.Background(), server.URL+"/repo.git", options(authority))

			require.NoError(t, err)
			assert.True(t, hook.done.Load())
		})
	}
}

func TestAPushPresentsTheClientCertificate(t *testing.T) {
	install(t, &Transport{})
	accept := receivePack(t, nil, func(http.ResponseWriter, *http.Request) {})
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.TLS.PeerCertificates) == 0 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		accept(w, r)
	}))
	server.TLS = &tls.Config{ClientAuth: tls.RequestClientCert}
	server.StartTLS()
	t.Cleanup(server.Close)
	// The certificate of the server does for a client too.
	certificate := server.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(certificate.PrivateKey)
	require.NoError(t, err)

	err = push(t, context.Background(), server.URL+"/repo.git", git.PushOptions{
		InsecureSkipTLS: true,
		ClientCert:      pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Certificate[0]}),
		ClientKey:       pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}),
	})

	require.NoError(t, err)
}

func TestAPushGoesThroughTheProxyGiven(t *testing.T) {
	install(t, &Transport{})
	accept := receivePack(t, nil, func(http.ResponseWriter, *http.Request) {})
	var asked atomic.Value
	proxy := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Store(r.URL.Host)
		accept(w, r)
	}))

	err := push(t, context.Background(), "http://forge.invalid/repo.git",
		git.PushOptions{ProxyOptions: transport.ProxyOptions{URL: proxy.URL}})

	require.NoError(t, err)
	assert.Equal(t, "forge.invalid", asked.Load())
}

func TestUnusableConnectionOptionsFailThePush(t *testing.T) {
	for name, options := range map[string]git.PushOptions{
		"a client certificate which is none": {ClientCert: []byte("none"), ClientKey: []byte("none")},
		"a proxy URL which is none":          {ProxyOptions: transport.ProxyOptions{URL: "http://%zz"}},
	} {
		t.Run(name, func(t *testing.T) {
			install(t, &Transport{})

			err := push(t, context.Background(), "https://forge.invalid/repo.git", options)

			assert.Error(t, err)
		})
	}
}
