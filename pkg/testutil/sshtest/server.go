// Package sshtest is an in-process SSH server standing in for a forge's git
// endpoint, for tests that need to control what the server does and see what the
// client does to the connection.
//
// Like a forge, it can tell when the client closes a session before the command
// it ran has ended: that is what Closed reports.
package sshtest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/runetes/maiao/pkg/testutil"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Session is one command a client asked the server to run.
type Session struct {
	// Channel carries the command's standard input and output.
	ssh.Channel
	// Command is the command line the client asked for.
	Command string
	// Closed is closed once the client has closed the session or dropped the
	// connection while the server still had it open. A forge kills the command
	// when that happens.
	Closed <-chan struct{}
}

// Exit ends the command the way sshd does: the exit status, then the end of the
// session.
func (s *Session) Exit(status uint32) {
	_, _ = s.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
	_ = s.Close()
}

// Advertise sends the references of an empty repository, with the capabilities
// given, which is how a receive-pack conversation starts.
func (s *Session) Advertise(capabilities ...capability.Capability) error {
	refs := packp.NewAdvRefs()
	for _, c := range capabilities {
		if err := refs.Capabilities.Set(c); err != nil {
			return err
		}
	}
	return refs.Encode(s)
}

// ReadPush reads the reference updates of a push and the pack that follows them,
// up to the end of the client's input.
func (s *Session) ReadPush() (*packp.ReferenceUpdateRequest, error) {
	req := packp.NewReferenceUpdateRequest()
	if err := req.Decode(s); err != nil {
		return nil, err
	}
	if req.Packfile != nil {
		if _, err := io.Copy(io.Discard, req.Packfile); err != nil {
			return nil, err
		}
	}
	return req, nil
}

// Report writes a report-status answering req on w. Every reference is accepted
// but those in rejected, which maps a reference name to the reason.
func Report(w io.Writer, req *packp.ReferenceUpdateRequest, rejected map[string]string) error {
	report := packp.NewReportStatus()
	report.UnpackStatus = "ok"
	for _, command := range req.Commands {
		status := "ok"
		if reason, ok := rejected[command.Name.String()]; ok {
			status = reason
		}
		report.CommandStatuses = append(report.CommandStatuses, &packp.CommandStatus{
			ReferenceName: command.Name,
			Status:        status,
		})
	}
	return report.Encode(w)
}

// Server accepts SSH connections on the loopback interface and hands every
// command to its handler.
type Server struct {
	addr       string
	hostKey    ssh.Signer
	clientKey  []byte
	clientPub  ssh.PublicKey
	handler    func(*Session)
	mu         sync.Mutex
	conns      []net.Conn
	inProgress sync.WaitGroup
}

// New starts a server which runs handler for each command. It is stopped, and
// every handler waited for, when the test ends.
func New(t testing.TB, handler func(*Session)) *Server {
	t.Helper()
	_, hostPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostKey, err := ssh.NewSignerFromKey(hostPrivate)
	if err != nil {
		t.Fatal(err)
	}
	clientPublic, clientPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientPEM, err := ssh.MarshalPrivateKey(clientPrivate, "")
	if err != nil {
		t.Fatal(err)
	}
	clientPub, err := ssh.NewPublicKey(clientPublic)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{
		addr:      listener.Addr().String(),
		hostKey:   hostKey,
		clientKey: pem.EncodeToMemory(clientPEM),
		clientPub: clientPub,
		handler:   handler,
	}
	s.inProgress.Add(1)
	go s.serve(listener)
	t.Cleanup(func() {
		_ = listener.Close()
		s.mu.Lock()
		for _, conn := range s.conns {
			_ = conn.Close()
		}
		s.mu.Unlock()
		s.inProgress.Wait()
	})
	return s
}

// URL is the remote URL of the repository at path, such as "owner/repo.git".
func (s *Server) URL(path string) string {
	return "ssh://git@" + s.addr + "/" + path
}

// IsolateHome gives the test a home directory holding what a user of this
// server would have: an ssh configuration naming the identity the server
// accepts, and the server's key in known_hosts.
func (s *Server) IsolateHome(t testing.TB) string {
	t.Helper()
	home := testutil.IsolateHome(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	t.Setenv("SSH_KNOWN_HOSTS", "")
	s.write(t, filepath.Join(home, ".ssh", "id_test"), s.clientKey)
	s.write(t, filepath.Join(home, ".ssh", "config"),
		[]byte("Host 127.0.0.1\n  IdentityFile ~/.ssh/id_test\n  IdentitiesOnly yes\n"))
	s.write(t, filepath.Join(home, ".ssh", "known_hosts"), []byte(s.KnownHostsLine(s.hostKey.PublicKey())))
	return home
}

// KnownHostsLine is the known_hosts entry recording key as this server's.
func (s *Server) KnownHostsLine(key ssh.PublicKey) string {
	return knownhosts.Line([]string{knownhosts.Normalize(s.addr)}, key) + "\n"
}

// HostKey is the key the server presents.
func (s *Server) HostKey() ssh.PublicKey {
	return s.hostKey.PublicKey()
}

// ClientPublicKey is the only key the server accepts.
func (s *Server) ClientPublicKey() ssh.PublicKey {
	return s.clientPub
}

func (s *Server) write(t testing.TB, path string, content []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
}

func (s *Server) serve(listener net.Listener) {
	defer s.inProgress.Done()
	config := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if string(key.Marshal()) != string(s.clientPub.Marshal()) {
				return nil, os.ErrPermission
			}
			return nil, nil
		},
	}
	config.AddHostKey(s.hostKey)
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns = append(s.conns, conn)
		s.mu.Unlock()
		s.inProgress.Add(1)
		go func() {
			defer s.inProgress.Done()
			s.serveConn(conn, config)
		}()
	}
}

func (s *Server) serveConn(conn net.Conn, config *ssh.ServerConfig) {
	defer conn.Close()
	_, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(requests)
	for newChannel := range channels {
		channel, channelRequests, err := newChannel.Accept()
		if err != nil {
			return
		}
		s.inProgress.Add(1)
		go func() {
			defer s.inProgress.Done()
			s.serveChannel(channel, channelRequests)
		}()
	}
}

func (s *Server) serveChannel(channel ssh.Channel, requests <-chan *ssh.Request) {
	closed := make(chan struct{})
	started := make(chan string, 1)
	go func() {
		// The requests of a channel end when the client closes it or the
		// connection goes away.
		defer close(closed)
		defer close(started)
		for request := range requests {
			if request.Type != "exec" {
				_ = request.Reply(false, nil)
				continue
			}
			var payload struct{ Command string }
			err := ssh.Unmarshal(request.Payload, &payload)
			_ = request.Reply(err == nil, nil)
			if err == nil {
				started <- payload.Command
			}
		}
	}()
	command, ok := <-started
	if !ok {
		return
	}
	s.handler(&Session{Channel: channel, Command: command, Closed: closed})
}
