package sshtransport

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/sideband"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/runetes/maiao/pkg/log"
	"golang.org/x/crypto/ssh"
)

// errorLineTimeout bounds the wait for the server to say why it advertised
// nothing.
const errorLineTimeout = 10 * time.Second

var (
	errWaitTimeout      = errors.New("timed out waiting for the server to end the session")
	errErrorLineTimeout = errors.New("timed out waiting for the server to say why it advertised nothing")
)

// warnings is where the user is told what a successful push cannot tell them.
var warnings io.Writer = os.Stderr

// receivePackSession is one conversation with git-receive-pack.
type receivePackSession struct {
	client      *ssh.Client
	command     *ssh.Session
	stdin       io.WriteCloser
	stdout      io.Reader
	stderr      *serverOutput
	waitTimeout time.Duration
	advertised  *packp.AdvRefs
	// conversationOver is set once the server expects nothing more from the
	// client, so that Close does not tell it there is nothing to push.
	conversationOver bool
}

var _ transport.ReceivePackSession = &receivePackSession{}

func newReceivePackSession(ep *transport.Endpoint, auth transport.AuthMethod, waitTimeout time.Duration) (*receivePackSession, error) {
	client, err := connect(ep, auth)
	if err != nil {
		return nil, err
	}
	s := &receivePackSession{client: client, waitTimeout: waitTimeout}
	if err := s.start(fmt.Sprintf("%s '%s'", transport.ReceivePackServiceName, ep.Path)); err != nil {
		_ = client.Close()
		return nil, err
	}
	return s, nil
}

func (s *receivePackSession) start(commandLine string) error {
	var err error
	if s.command, err = s.client.NewSession(); err != nil {
		return err
	}
	if s.stdin, err = s.command.StdinPipe(); err != nil {
		return err
	}
	if s.stdout, err = s.command.StdoutPipe(); err != nil {
		return err
	}
	stderr, err := s.command.StderrPipe()
	if err != nil {
		return err
	}
	if err := s.command.Start(commandLine); err != nil {
		return err
	}
	s.stderr = readServerOutput(stderr)
	return nil
}

// abortOn drops the connection when ctx ends, which unblocks whatever is reading
// from or writing to the server. The function returned stops watching.
func (s *receivePackSession) abortOn(ctx context.Context) func() bool {
	return context.AfterFunc(ctx, s.abort)
}

func (s *receivePackSession) abort() {
	_ = s.client.Close()
}

// contextError prefers the reason ctx ended over err, which is then only the
// consequence of the connection being dropped.
func contextError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (s *receivePackSession) AdvertisedReferences() (*packp.AdvRefs, error) {
	return s.AdvertisedReferencesContext(context.Background())
}

func (s *receivePackSession) AdvertisedReferencesContext(ctx context.Context) (*packp.AdvRefs, error) {
	if s.advertised != nil {
		return s.advertised, nil
	}
	defer s.abortOn(ctx)()

	refs := packp.NewAdvRefs()
	if err := refs.Decode(s.stdout); err != nil {
		if err := s.advertisementError(err); err != nil {
			return nil, contextError(ctx, err)
		}
	}
	transport.FilterUnsupportedCapabilities(refs.Capabilities)
	s.advertised = refs
	return refs, nil
}

// advertisementError is what a failure to read the advertisement means, which is
// nothing at all for an empty repository.
func (s *receivePackSession) advertisementError(err error) error {
	var errLine *pktline.ErrorLine
	var unexpected *packp.ErrUnexpectedData
	switch {
	case errors.As(err, &errLine):
		if isRepositoryNotFound(errLine.Text) {
			return transport.ErrRepositoryNotFound
		}
		return errLine
	case errors.Is(err, packp.ErrEmptyInput):
		// The server said nothing on its output: the reason is on its error one.
		s.conversationOver = true
		return s.stderrError()
	case errors.Is(err, packp.ErrEmptyAdvRefs):
		return nil
	case errors.As(err, &unexpected) && isRepositoryNotFound(string(unexpected.Data)):
		return transport.ErrRepositoryNotFound
	}
	return err
}

func (s *receivePackSession) stderrError() error {
	timer := time.NewTimer(errorLineTimeout)
	defer timer.Stop()
	select {
	case <-timer.C:
		return errErrorLineTimeout
	case line, ok := <-s.stderr.firstLine:
		if !ok || line == "" {
			return io.ErrUnexpectedEOF
		}
		if isRepositoryNotFound(line) {
			return transport.ErrRepositoryNotFound
		}
		return fmt.Errorf("unknown error: %s", line)
	}
}

// isRepositoryNotFound recognises how the forges say a repository is not there,
// or not for this user.
func isRepositoryNotFound(message string) bool {
	for _, notFound := range []string{
		"Repository not found.",
		"repository does not exist.",
		"does not appear to be a git repository",
		"no such repository",
		"access denied",
		"Repository does not exist or you do not have access",
		"The project you were looking for could not be found",
	} {
		if strings.Contains(message, notFound) {
			return true
		}
	}
	return false
}

// ReceivePack sends the push, reads the server's report, then lets the server
// finish: it does not return before the server has ended the session, or the
// wait timed out.
func (s *receivePackSession) ReceivePack(ctx context.Context, req *packp.ReferenceUpdateRequest) (*packp.ReportStatus, error) {
	if _, err := s.AdvertisedReferencesContext(ctx); err != nil {
		return nil, err
	}
	s.conversationOver = true
	defer s.abortOn(ctx)()

	if err := req.Encode(s.stdin); err != nil {
		return nil, contextError(ctx, err)
	}
	if err := s.stdin.Close(); err != nil {
		return nil, contextError(ctx, err)
	}

	output := s.stdout
	var demuxer *sideband.Demuxer
	switch {
	case req.Capabilities.Supports(capability.Sideband64k):
		demuxer = sideband.NewDemuxer(sideband.Sideband64k, s.stdout)
	case req.Capabilities.Supports(capability.Sideband):
		demuxer = sideband.NewDemuxer(sideband.Sideband, s.stdout)
	}
	if demuxer != nil {
		demuxer.Progress = req.Progress
		output = demuxer
	}

	if !req.Capabilities.Supports(capability.ReportStatus) {
		// The exit status is all that says how the push went.
		return nil, contextError(ctx, s.waitForEnd(output))
	}

	report := packp.NewReportStatus()
	decodeErr := report.Decode(output)
	// The server is waited on whatever the report says, and when it says nothing
	// readable: references may be updated, even by a push reporting that one was
	// refused, and the server still has work to do for them.
	err := s.waitForEnd(output)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if decodeErr != nil {
		return nil, unreadReportError(decodeErr, err)
	}
	if err != nil {
		// The report is what says how the push went. git ignores the status of
		// post-receive too. This is not logged: the log is silent by default, and
		// whoever pushed has to know the forge may have missed the push.
		fmt.Fprintf(warnings,
			"warning: the server reported the status of the push but did not end it cleanly: %v\nWhat it runs after a push may not have completed.\n",
			err)
	}
	return report, report.Error()
}

// unreadReportError is the failure of a push whose report could not be read. How
// the session ended, when it did not end well, is often what says why.
func unreadReportError(decodeErr, endErr error) error {
	if endErr == nil {
		return fmt.Errorf("failed to read the report of the server: %w", decodeErr)
	}
	return fmt.Errorf("failed to read the report of the server: %w; the session ended with: %w", decodeErr, endErr)
}

// waitForEnd reads the server's output to its end and waits for the command to
// exit. Past the wait timeout it drops the connection and gives up.
func (s *receivePackSession) waitForEnd(output io.Reader) error {
	ended := make(chan error, 1)
	go func() {
		// Reading through the demultiplexer first hands the progress messages which
		// follow the report to the caller.
		_, readErr := io.Copy(io.Discard, output)
		if _, err := io.Copy(io.Discard, s.stdout); readErr == nil {
			readErr = err
		}
		err := s.command.Wait()
		<-s.stderr.done
		if err == nil {
			err = readErr
		}
		ended <- err
	}()

	timer := time.NewTimer(s.waitTimeout)
	defer timer.Stop()
	select {
	case err := <-ended:
		return err
	case <-timer.C:
		s.abort()
		<-ended
		return fmt.Errorf("%w after %s", errWaitTimeout, s.waitTimeout)
	}
}

// Close ends the session. A session which pushed nothing tells the server so
// first.
func (s *receivePackSession) Close() error {
	if !s.conversationOver {
		s.conversationOver = true
		// A server which is gone does not need telling.
		_, _ = s.stdin.Write(pktline.FlushPkt)
	}
	// The command is usually over, in which case closing its session says so with
	// an error that means nothing.
	_ = s.command.Close()
	if err := s.client.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		return err
	}
	return nil
}

// serverOutput is what the server writes on its error output, where it says why
// it refused and where hooks print. It is read as it arrives, since a server
// whose output is not read stops, and kept for debugging.
type serverOutput struct {
	// firstLine yields the first line saying something, or is closed if there is
	// none.
	firstLine <-chan string
	// done is closed once the output has been read to its end.
	done <-chan struct{}
}

// progressBar matches the lines servers draw around their messages.
var progressBar = regexp.MustCompile("^remote:( =*){0,1}$")

func readServerOutput(r io.Reader) *serverOutput {
	firstLine := make(chan string, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		reader := bufio.NewReader(r)
		found := false
		for {
			// A line longer than the buffer comes in pieces, so no line can make
			// the buffer grow.
			chunk, err := reader.ReadSlice('\n')
			if line := strings.TrimRight(string(chunk), "\r\n"); line != "" {
				log.Logger.Debugf("server: %s", line)
				if !found && !progressBar.MatchString(line) {
					found = true
					firstLine <- line
				}
			}
			if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
				break
			}
		}
		if !found {
			close(firstLine)
		}
	}()
	return &serverOutput{firstLine: firstLine, done: done}
}
