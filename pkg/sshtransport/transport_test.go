package sshtransport

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/memfs"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/sideband"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"github.com/go-git/go-git/v5/storage/memory"
	"github.com/runetes/maiao/pkg/credentials"
	"github.com/runetes/maiao/pkg/log"
	mssh "github.com/runetes/maiao/pkg/ssh"
	"github.com/runetes/maiao/pkg/testutil/sshtest"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

// hookRuntime stands for the time the server works after its report. A client
// which closes on the report does so well inside it.
const hookRuntime = 150 * time.Millisecond

// promptly is how soon something which must not wait has to be over. It is far
// below the wait timeout of the tests which use it, and far above what a loaded
// machine needs.
const promptly = 20 * time.Second

// pushed is one push to a server.
type pushed struct {
	url      string
	timeout  time.Duration
	progress io.Writer
	auth     func(*transport.Endpoint) transport.AuthMethod
}

func gitAuth(ep *transport.Endpoint) transport.AuthMethod {
	return &credentials.GitAuth{Endpoint: ep}
}

// run pushes the commit of a new repository the way maiao does, through go-git,
// with this transport installed.
func (p pushed) run(t *testing.T, ctx context.Context) error {
	t.Helper()
	if p.timeout == 0 {
		p.timeout = time.Minute
	}
	if p.auth == nil {
		p.auth = gitAuth
	}
	install(t, &Transport{WaitTimeout: p.timeout})
	repo, _ := oneCommit(t)
	remote := git.NewRemote(repo.Storer, &config.RemoteConfig{Name: "origin", URLs: []string{p.url}})
	endpoint, err := transport.NewEndpoint(p.url)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		done <- remote.PushContext(ctx, &git.PushOptions{
			RemoteName: "origin",
			RefSpecs:   []config.RefSpec{toPush},
			Auth:       p.auth(endpoint),
			Progress:   p.progress,
		})
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(promptly):
		t.Fatal("the push did not return")
		return nil
	}
}

// toPush sends the branch of oneCommit.
const toPush = config.RefSpec("refs/heads/master:refs/heads/topic")

// oneCommit is a repository holding something to push. It lives in memory: these
// tests are about the connection.
func oneCommit(t *testing.T) (*git.Repository, plumbing.Hash) {
	t.Helper()
	repo, err := git.Init(memory.NewStorage(), memfs.New())
	require.NoError(t, err)
	worktree, err := repo.Worktree()
	require.NoError(t, err)
	hash, err := worktree.Commit("a commit", &git.CommitOptions{
		AllowEmptyCommits: true,
		Author:            &object.Signature{Name: "maiao tests", Email: "maiao-tests@example.com"},
	})
	require.NoError(t, err)
	return repo, hash
}

func install(t *testing.T, tr transport.Transport) {
	t.Helper()
	previous := client.Protocols["ssh"]
	client.InstallProtocol("ssh", tr)
	t.Cleanup(func() { client.InstallProtocol("ssh", previous) })
}

// server starts a server and gives the test the home of one of its users.
func server(t *testing.T, handler func(*sshtest.Session)) *sshtest.Server {
	t.Helper()
	s := sshtest.New(t, handler)
	s.IsolateHome(t)
	return s
}

// receive advertises the capabilities and reads the push.
func receive(t *testing.T, s *sshtest.Session, capabilities ...capability.Capability) (*packp.ReferenceUpdateRequest, bool) {
	if !assert.NoError(t, s.Advertise(capabilities...)) {
		return nil, false
	}
	req, err := s.ReadPush()
	return req, assert.NoError(t, err)
}

// acceptPush receives a push and reports it successful.
func acceptPush(t *testing.T, s *sshtest.Session) bool {
	req, ok := receive(t, s, capability.ReportStatus)
	return ok && assert.NoError(t, sshtest.Report(s, req, nil))
}

// postReceive is what a server does once it has reported: it takes a while, and
// is abandoned if the client closes the session meanwhile.
type postReceive chan bool

func (p postReceive) run(s *sshtest.Session) {
	select {
	case <-s.Closed:
		p <- false
	case <-time.After(hookRuntime):
		p <- true
	}
}

func (p postReceive) assertCompleted(t *testing.T) {
	t.Helper()
	select {
	case completed := <-p:
		assert.True(t, completed, "post-receive abandoned: the client closed the session before the server ended it")
	case <-time.After(promptly):
		t.Fatal("the server never ran post-receive")
	}
}

func captureLogs(t *testing.T) *logtest.Hook {
	t.Helper()
	hooks := log.Logger.ReplaceHooks(logrus.LevelHooks{})
	level := log.Logger.GetLevel()
	hook := logtest.NewLocal(log.Logger)
	t.Cleanup(func() {
		log.Logger.ReplaceHooks(hooks)
		log.Logger.SetLevel(level)
	})
	return hook
}

func entries(hook *logtest.Hook, level logrus.Level) []string {
	messages := []string{}
	for _, entry := range hook.AllEntries() {
		if entry.Level == level {
			messages = append(messages, entry.Message)
		}
	}
	return messages
}

// captureWarnings collects what the user is told, which must reach them whatever
// the log level is. It is to be read once the push has returned.
func captureWarnings(t *testing.T) *bytes.Buffer {
	t.Helper()
	previous := warnings
	t.Cleanup(func() { warnings = previous })
	buffer := &bytes.Buffer{}
	warnings = buffer
	return buffer
}

func TestPushAsksForReceivePackOnThePathOfTheRemote(t *testing.T) {
	commands := make(chan string, 1)
	s := server(t, func(s *sshtest.Session) {
		commands <- s.Command
		if acceptPush(t, s) {
			s.Exit(0)
		}
	})

	require.NoError(t, pushed{url: s.URL("owner/repo.git")}.run(t, context.Background()))

	assert.Equal(t, "git-receive-pack '/owner/repo.git'", <-commands)
}

func TestFetchingStaysGoGitsOwn(t *testing.T) {
	commands := make(chan string, 1)
	s := server(t, func(s *sshtest.Session) {
		commands <- s.Command
		s.Exit(1)
	})
	endpoint, err := transport.NewEndpoint(s.URL("owner/repo.git"))
	require.NoError(t, err)

	session, err := (&Transport{}).NewUploadPackSession(endpoint, gitAuth(endpoint))
	require.NoError(t, err)
	defer session.Close()

	assert.Equal(t, "git-upload-pack '/owner/repo.git'", <-commands)
}

func TestARejectedReferenceIsReportedOnceTheServerIsDone(t *testing.T) {
	work := make(postReceive, 1)
	s := server(t, func(s *sshtest.Session) {
		req, ok := receive(t, s, capability.ReportStatus)
		if !ok || !assert.NoError(t, sshtest.Report(s, req, map[string]string{"refs/heads/topic": "hook declined"})) {
			return
		}
		work.run(s)
		s.Exit(0)
	})

	err := pushed{url: s.URL("repo.git")}.run(t, context.Background())

	assert.ErrorContains(t, err, "command error on refs/heads/topic: hook declined")
	work.assertCompleted(t)
}

func TestWithoutAReportTheExitStatusIsTheOutcome(t *testing.T) {
	for name, status := range map[string]uint32{"success": 0, "failure": 1} {
		t.Run(name, func(t *testing.T) {
			work := make(postReceive, 1)
			s := server(t, func(s *sshtest.Session) {
				if _, ok := receive(t, s); !ok {
					return
				}
				work.run(s)
				s.Exit(status)
			})

			err := pushed{url: s.URL("repo.git")}.run(t, context.Background())

			work.assertCompleted(t)
			if status == 0 {
				assert.NoError(t, err)
				return
			}
			var exit *ssh.ExitError
			require.ErrorAs(t, err, &exit)
			assert.Equal(t, 1, exit.ExitStatus())
		})
	}
}

// A report which cannot be read says nothing of what the server updated, so the
// server may well have work to do. The push fails, with how the server ended.
func TestAReportWhichCannotBeReadIsWaitedOnAndFailsThePush(t *testing.T) {
	for name, tc := range map[string]struct {
		capabilities []capability.Capability
		report       func(*sshtest.Session) error
		decodeError  string
	}{
		"no report": {
			report:      func(s *sshtest.Session) error { return s.CloseWrite() },
			decodeError: "unexpected EOF",
		},
		"truncated report": {
			report: func(s *sshtest.Session) error {
				if err := pktline.NewEncoder(s).EncodeString("unpack ok\n"); err != nil {
					return err
				}
				return s.CloseWrite()
			},
			decodeError: "missing flush",
		},
		"malformed report": {
			report:      func(s *sshtest.Session) error { return pktline.NewEncoder(s).EncodeString("nonsense\n") },
			decodeError: "malformed unpack status: nonsense",
		},
		"sideband error": {
			capabilities: []capability.Capability{capability.Sideband64k},
			report: func(s *sshtest.Session) error {
				_, err := sideband.NewMuxer(sideband.Sideband64k, s).WriteChannel(sideband.ErrorMessage, []byte("out of disk"))
				return err
			},
			decodeError: "unexpected error: out of disk",
		},
	} {
		t.Run(name, func(t *testing.T) {
			work := make(postReceive, 1)
			s := server(t, func(s *sshtest.Session) {
				if _, ok := receive(t, s, append(tc.capabilities, capability.ReportStatus)...); !ok {
					return
				}
				assert.NoError(t, tc.report(s))
				work.run(s)
				s.Exit(1)
			})
			var progress io.Writer
			if len(tc.capabilities) > 0 {
				progress = io.Discard
			}

			err := pushed{url: s.URL("repo.git"), progress: progress}.run(t, context.Background())

			work.assertCompleted(t)
			assert.ErrorContains(t, err, tc.decodeError)
			var exit *ssh.ExitError
			require.ErrorAs(t, err, &exit)
			assert.Equal(t, 1, exit.ExitStatus())
		})
	}
}

func TestAMissingReportFailsThePushOfAServerExitingCleanly(t *testing.T) {
	work := make(postReceive, 1)
	s := server(t, func(s *sshtest.Session) {
		if _, ok := receive(t, s, capability.ReportStatus); !ok {
			return
		}
		assert.NoError(t, s.CloseWrite())
		work.run(s)
		s.Exit(0)
	})

	err := pushed{url: s.URL("repo.git")}.run(t, context.Background())

	work.assertCompleted(t)
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
}

func TestAServerWhichNeverEndsAfterABadReportIsGivenUpOn(t *testing.T) {
	s := server(t, func(s *sshtest.Session) {
		if _, ok := receive(t, s, capability.ReportStatus); ok {
			assert.NoError(t, s.CloseWrite())
			<-s.Closed
		}
	})

	err := pushed{url: s.URL("repo.git"), timeout: 200 * time.Millisecond}.run(t, context.Background())

	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
	assert.ErrorIs(t, err, errWaitTimeout)
}

func TestAnUncleanEndAfterASuccessfulReportIsAWarning(t *testing.T) {
	for name, end := range map[string]func(*sshtest.Session){
		"non-zero exit status": func(s *sshtest.Session) { s.Exit(1) },
		"no exit status":       func(s *sshtest.Session) { _ = s.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			told := captureWarnings(t)
			s := server(t, func(s *sshtest.Session) {
				if acceptPush(t, s) {
					end(s)
				}
			})

			require.NoError(t, pushed{url: s.URL("repo.git")}.run(t, context.Background()))

			assert.Contains(t, told.String(), "did not end it cleanly")
		})
	}
}

func TestACleanEndIsNoWarning(t *testing.T) {
	told := captureWarnings(t)
	s := server(t, func(s *sshtest.Session) {
		if acceptPush(t, s) {
			s.Exit(0)
		}
	})

	require.NoError(t, pushed{url: s.URL("repo.git")}.run(t, context.Background()))

	assert.Empty(t, told.String())
}

func TestAServerWhichNeverEndsTheSessionIsGivenUpOn(t *testing.T) {
	told := captureWarnings(t)
	closed := make(chan struct{})
	s := server(t, func(s *sshtest.Session) {
		if acceptPush(t, s) {
			<-s.Closed
			close(closed)
		}
	})

	err := pushed{url: s.URL("repo.git"), timeout: 200 * time.Millisecond}.run(t, context.Background())

	require.NoError(t, err, "the references are updated")
	assert.Contains(t, told.String(), "timed out waiting for the server to end the session after 200ms")
	select {
	case <-closed:
	case <-time.After(promptly):
		t.Fatal("the connection was left open")
	}
}

func TestAServerWhichNeverEndsAPushWithoutAReportFailsIt(t *testing.T) {
	s := server(t, func(s *sshtest.Session) {
		if _, ok := receive(t, s); ok {
			<-s.Closed
		}
	})

	err := pushed{url: s.URL("repo.git"), timeout: 200 * time.Millisecond}.run(t, context.Background())

	assert.ErrorIs(t, err, errWaitTimeout)
}

func TestProgressSentAfterTheReportReachesTheCaller(t *testing.T) {
	work := make(postReceive, 1)
	s := server(t, func(s *sshtest.Session) {
		req, ok := receive(t, s, capability.ReportStatus, capability.Sideband64k)
		if !ok || !assert.True(t, req.Capabilities.Supports(capability.Sideband64k)) {
			return
		}
		report := &bytes.Buffer{}
		if !assert.NoError(t, sshtest.Report(report, req, nil)) {
			return
		}
		muxer := sideband.NewMuxer(sideband.Sideband64k, s)
		_, err := muxer.WriteChannel(sideband.PackData, report.Bytes())
		assert.NoError(t, err)
		work.run(s)
		_, err = muxer.WriteChannel(sideband.ProgressMessage, []byte("post-receive done\n"))
		assert.NoError(t, err)
		assert.NoError(t, pktline.NewEncoder(s).Flush())
		s.Exit(0)
	})
	progress := &bytes.Buffer{}

	err := pushed{url: s.URL("repo.git"), progress: progress}.run(t, context.Background())

	require.NoError(t, err)
	work.assertCompleted(t)
	assert.Equal(t, "post-receive done\n", progress.String())
}

func TestNoSidebandIsAskedForWithoutProgress(t *testing.T) {
	asked := make(chan bool, 1)
	s := server(t, func(s *sshtest.Session) {
		req, ok := receive(t, s, capability.ReportStatus, capability.Sideband64k)
		if !ok {
			return
		}
		asked <- req.Capabilities.Supports(capability.Sideband64k)
		assert.NoError(t, sshtest.Report(s, req, nil))
		s.Exit(0)
	})

	require.NoError(t, pushed{url: s.URL("repo.git")}.run(t, context.Background()))

	assert.False(t, <-asked)
}

// The channel of a session stops taking output the client does not read, long
// before the amount written here.
func TestALotOfServerOutputDoesNotStallThePush(t *testing.T) {
	logs := captureLogs(t)
	log.Logger.SetLevel(logrus.DebugLevel)
	written := make(chan error, 1)
	s := server(t, func(s *sshtest.Session) {
		if !acceptPush(t, s) {
			return
		}
		_, err := io.WriteString(s.Stderr(), "remote: first line\n"+strings.Repeat("x", 3<<20)+"\nlast line")
		written <- err
		s.Exit(0)
	})

	require.NoError(t, pushed{url: s.URL("repo.git")}.run(t, context.Background()))

	require.NoError(t, <-written)
	output := []string{}
	for _, message := range entries(logs, logrus.DebugLevel) {
		if strings.HasPrefix(message, "server: ") {
			output = append(output, strings.TrimPrefix(message, "server: "))
		}
	}
	require.NotEmpty(t, output)
	assert.Equal(t, "remote: first line", output[0])
	assert.Equal(t, "last line", output[len(output)-1])
}

func TestCancellingThePushUnblocksIt(t *testing.T) {
	for name, hang := range map[string]func(*testing.T, *sshtest.Session){
		"before the advertisement": func(*testing.T, *sshtest.Session) {},
		"before the report": func(t *testing.T, s *sshtest.Session) {
			receive(t, s, capability.ReportStatus)
		},
		"after the report": func(t *testing.T, s *sshtest.Session) {
			acceptPush(t, s)
		},
		"after a report which cannot be read": func(t *testing.T, s *sshtest.Session) {
			if _, ok := receive(t, s, capability.ReportStatus); ok {
				assert.NoError(t, s.CloseWrite())
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s := server(t, func(s *sshtest.Session) {
				hang(t, s)
				// Lets the client read what was sent and block on what is not.
				select {
				case <-s.Closed:
				case <-time.After(hookRuntime):
					cancel()
					<-s.Closed
				}
			})

			err := pushed{url: s.URL("repo.git")}.run(t, ctx)

			assert.ErrorIs(t, err, context.Canceled)
		})
	}
}

func TestNothingToPushTellsTheServerAndCloses(t *testing.T) {
	head := make(chan plumbing.Hash, 1)
	said := make(chan []byte, 1)
	s := server(t, func(s *sshtest.Session) {
		refs := packp.NewAdvRefs()
		assert.NoError(t, refs.Capabilities.Set(capability.ReportStatus))
		refs.References["refs/heads/topic"] = <-head
		if !assert.NoError(t, refs.Encode(s)) {
			return
		}
		flush := make([]byte, 4)
		_, err := io.ReadFull(s, flush)
		assert.NoError(t, err)
		said <- flush
		s.Exit(0)
	})
	install(t, &Transport{})
	repo, hash := oneCommit(t)
	head <- hash
	remote := git.NewRemote(repo.Storer, &config.RemoteConfig{Name: "origin", URLs: []string{s.URL("repo.git")}})
	endpoint, err := transport.NewEndpoint(s.URL("repo.git"))
	require.NoError(t, err)

	err = remote.Push(&git.PushOptions{
		RemoteName: "origin",
		RefSpecs:   []config.RefSpec{toPush},
		Auth:       gitAuth(endpoint),
	})

	assert.Equal(t, git.NoErrAlreadyUpToDate, err)
	select {
	case flush := <-said:
		assert.Equal(t, pktline.FlushPkt, flush)
	case <-time.After(promptly):
		t.Fatal("the server was not told there is nothing to push")
	}
}

// An empty repository may advertise nothing at all, not even a capability.
func TestAnEmptyAdvertisementStillPushes(t *testing.T) {
	received := make(chan int, 1)
	s := server(t, func(s *sshtest.Session) {
		if !assert.NoError(t, pktline.NewEncoder(s).Flush()) {
			return
		}
		req, err := s.ReadPush()
		if !assert.NoError(t, err) {
			return
		}
		received <- len(req.Commands)
		s.Exit(0)
	})

	require.NoError(t, pushed{url: s.URL("repo.git")}.run(t, context.Background()))

	assert.Equal(t, 1, <-received)
}

func TestWhyThereIsNoAdvertisementIsReported(t *testing.T) {
	onStderr := func(message string) func(*sshtest.Session) {
		return func(s *sshtest.Session) {
			_, _ = io.WriteString(s.Stderr(), message+"\n")
			s.Exit(1)
		}
	}
	for name, tc := range map[string]struct {
		server func(*sshtest.Session)
		check  func(*testing.T, error)
	}{
		"repository not found on the error output": {
			server: onStderr("ERROR: Repository not found."),
			check: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, transport.ErrRepositoryNotFound)
			},
		},
		"another reason on the error output": {
			server: onStderr("remote: =====\nremote: you shall not pass"),
			check: func(t *testing.T, err error) {
				assert.EqualError(t, err, "unknown error: remote: you shall not pass")
			},
		},
		"no reason at all": {
			server: func(s *sshtest.Session) { s.Exit(1) },
			check: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
			},
		},
		"repository not found as an error packet": {
			server: func(s *sshtest.Session) {
				_ = pktline.NewEncoder(s).EncodeString("ERR access denied")
				s.Exit(1)
			},
			check: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, transport.ErrRepositoryNotFound)
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := server(t, tc.server)

			tc.check(t, pushed{url: s.URL("repo.git")}.run(t, context.Background()))
		})
	}
}

func TestAKeyTheServerRefusesFailsToAuthenticate(t *testing.T) {
	s := sshtest.New(t, func(*sshtest.Session) {})
	home := s.IsolateHome(t)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".ssh", "id_test"), newPrivateKey(t), 0600))

	err := pushed{url: s.URL("repo.git")}.run(t, context.Background())

	assert.ErrorContains(t, err, "ssh: unable to authenticate")
}

// maiao recognises a host key problem, and offers to resolve it, by the text of
// the error.
func TestHostKeyProblemsAreRecognised(t *testing.T) {
	for name, tc := range map[string]struct {
		knownHosts func(*testing.T, *sshtest.Server) string
		mismatch   bool
	}{
		"unknown host": {
			knownHosts: func(*testing.T, *sshtest.Server) string { return "" },
		},
		"changed key": {
			knownHosts: func(t *testing.T, s *sshtest.Server) string {
				return s.KnownHostsLine(s.ClientPublicKey())
			},
			mismatch: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := sshtest.New(t, func(*sshtest.Session) {})
			home := s.IsolateHome(t)
			require.NoError(t, os.WriteFile(filepath.Join(home, ".ssh", "known_hosts"), []byte(tc.knownHosts(t, s)), 0600))

			err := pushed{url: s.URL("repo.git")}.run(t, context.Background())

			_, mismatch, ok := mssh.IsKnownHostsError(err)
			require.True(t, ok, "not a host key error: %v", err)
			assert.Equal(t, tc.mismatch, mismatch)
		})
	}
}

func TestWithoutAuthTheDefaultOneIsBuilt(t *testing.T) {
	s := sshtest.New(t, func(s *sshtest.Session) {
		if acceptPush(t, s) {
			s.Exit(0)
		}
	})
	home := s.IsolateHome(t)
	key, err := os.ReadFile(filepath.Join(home, ".ssh", "id_test"))
	require.NoError(t, err)
	previous := gitssh.DefaultAuthBuilder
	t.Cleanup(func() { gitssh.DefaultAuthBuilder = previous })
	users := []string{}
	gitssh.DefaultAuthBuilder = func(user string) (gitssh.AuthMethod, error) {
		users = append(users, user)
		return gitssh.NewPublicKeys(user, key, "")
	}

	err = pushed{
		url:  s.URL("repo.git"),
		auth: func(*transport.Endpoint) transport.AuthMethod { return nil },
	}.run(t, context.Background())

	require.NoError(t, err)
	assert.Equal(t, []string{"git"}, users)
}

type notSSHAuth struct{}

func (notSSHAuth) Name() string   { return "not ssh" }
func (notSSHAuth) String() string { return "not ssh" }

func TestAnAuthMethodForAnotherProtocolIsRefused(t *testing.T) {
	endpoint, err := transport.NewEndpoint("ssh://git@127.0.0.1:1/repo.git")
	require.NoError(t, err)

	_, err = (&Transport{}).NewReceivePackSession(endpoint, notSSHAuth{})

	assert.True(t, errors.Is(err, transport.ErrInvalidAuthMethod), "%v", err)
}

type fakeSSHConfig map[string]string

func (c fakeSSHConfig) Get(alias, key string) string { return c[alias+" "+key] }

func TestTheSSHConfigurationSaysWhereToConnect(t *testing.T) {
	previous := gitssh.DefaultSSHConfig
	t.Cleanup(func() { gitssh.DefaultSSHConfig = previous })
	gitssh.DefaultSSHConfig = fakeSSHConfig{
		"alias Hostname":   "forge.example.com",
		"alias Port":       "2222",
		"renamed Hostname": "other.example.com",
	}
	for url, expected := range map[string]string{
		"ssh://git@alias/repo.git":                  "forge.example.com:2222",
		"ssh://git@renamed:2200/repo.git":           "other.example.com:2200",
		"ssh://git@plain.example.com/repo.git":      "plain.example.com:22",
		"ssh://git@plain.example.com:2200/repo.git": "plain.example.com:2200",
	} {
		endpoint, err := transport.NewEndpoint(url)
		require.NoError(t, err)

		assert.Equal(t, expected, hostWithPort(endpoint), url)
	}
}

// A proxy which cannot be used must fail the push rather than be bypassed.
func TestTheProxyOfTheEndpointIsUsed(t *testing.T) {
	endpoint, err := transport.NewEndpoint("ssh://git@127.0.0.1:1/repo.git")
	require.NoError(t, err)
	endpoint.Proxy = transport.ProxyOptions{URL: "unsupported://proxy.example.com"}

	_, err = (&Transport{}).NewReceivePackSession(endpoint, &gitssh.Password{
		User:                  "git",
		HostKeyCallbackHelper: gitssh.HostKeyCallbackHelper{HostKeyCallback: ssh.InsecureIgnoreHostKey()},
	})

	assert.ErrorContains(t, err, "unknown scheme: unsupported")
}

func newPrivateKey(t *testing.T) []byte {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(private, "")
	require.NoError(t, err)
	return pem.EncodeToMemory(block)
}
