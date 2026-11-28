// Package httptransport is go-git's HTTP transport with a push which lets the
// server finish.
//
// git reports a push successful before it runs post-receive, which is where a
// forge records the branches pushed. go-git returns as soon as it has read that
// report and leaves the rest of the response unread: the connection closes when
// the program exits. A server which has sent the report by then, and ties the
// process serving the push to the request, kills it. Here the response is read
// to its end before the push returns. contributing/docs/architecture.md says
// which servers this concerns.
//
// Everything else is go-git's own. It offers no access to the response, so the
// session is its own too, given an HTTP client which keeps hold of it.
package httptransport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
	"github.com/runetes/maiao/pkg/sshtransport"
)

var errWaitTimeout = errors.New("timed out waiting for the server to end the response")

// warnings is where the user is told what a successful push cannot tell them.
var warnings io.Writer = os.Stderr

// Transport is the HTTP and HTTPS transport. The zero value waits as long as the
// SSH one, sshtransport.DefaultWaitTimeout.
type Transport struct {
	// WaitTimeout bounds how long a push waits for the server to end the
	// response once it has reported on the push.
	WaitTimeout time.Duration
}

var _ transport.Transport = &Transport{}

// Install makes go-git use this transport for every HTTP and HTTPS remote.
func Install() {
	t := &Transport{}
	client.InstallProtocol("http", t)
	client.InstallProtocol("https", t)
}

// NewUploadPackSession fetches the way go-git does.
func (t *Transport) NewUploadPackSession(ep *transport.Endpoint, auth transport.AuthMethod) (transport.UploadPackSession, error) {
	return githttp.DefaultClient.NewUploadPackSession(ep, auth)
}

// NewReceivePackSession is go-git's session to push to ep.
func (t *Transport) NewReceivePackSession(ep *transport.Endpoint, auth transport.AuthMethod) (transport.ReceivePackSession, error) {
	roundTripper, ep, err := connectionOptions(ep)
	if err != nil {
		return nil, err
	}
	push := &pushResponse{next: roundTripper}
	session, err := githttp.NewClient(&http.Client{Transport: push}).NewReceivePackSession(ep, auth)
	if err != nil {
		return nil, err
	}
	timeout := t.WaitTimeout
	if timeout <= 0 {
		timeout = sshtransport.DefaultWaitTimeout
	}
	return &receivePackSession{ReceivePackSession: session, push: push, waitTimeout: timeout}, nil
}

// pushResponse keeps hold of the body of the answer to the push, which go-git
// neither reads to its end nor gives access to.
type pushResponse struct {
	next http.RoundTripper
	body io.ReadCloser
}

func (p *pushResponse) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := p.next.RoundTrip(req)
	// go-git reads and closes the body of any other answer itself.
	if err == nil && req.Method == http.MethodPost && res.StatusCode >= 200 && res.StatusCode < 300 {
		p.body = res.Body
	}
	return res, err
}

type receivePackSession struct {
	transport.ReceivePackSession
	push        *pushResponse
	waitTimeout time.Duration
}

// ReceivePack sends the push, reads the server's report, then lets the server
// finish: it does not return before the server has ended the response, or the
// wait timed out.
func (s *receivePackSession) ReceivePack(ctx context.Context, req *packp.ReferenceUpdateRequest) (*packp.ReportStatus, error) {
	// Ending the request is the only way to stop reading its response.
	requestCtx, abort := context.WithCancel(ctx)
	defer abort()

	report, pushErr := s.ReceivePackSession.ReceivePack(requestCtx, req)
	var endErr error
	if s.push.body != nil {
		// The server is waited on whatever the report says, and when it says
		// nothing readable: references may be updated, even by a push reporting
		// that one was refused, and the server still has work to do for them.
		endErr = s.waitForEnd(s.push.body, abort)
	}
	switch {
	case ctx.Err() != nil:
		// Over what go-git says, which does not wrap it.
		return nil, ctx.Err()
	case report == nil && pushErr == nil && req.Capabilities.Supports(capability.ReportStatus):
		// go-git makes nothing of an empty answer, which says nothing of what the
		// server updated.
		return nil, fmt.Errorf("failed to read the report of the server: %w", io.ErrUnexpectedEOF)
	case report == nil && pushErr != nil && endErr != nil:
		// How the response ended is often what says why there is no report.
		return nil, fmt.Errorf("%w; the response ended with: %w", pushErr, endErr)
	case report != nil && endErr != nil:
		// The report is what says how the push went. This is not logged: the log
		// is silent by default, and whoever pushed has to know the forge may have
		// missed the push.
		fmt.Fprintf(warnings,
			"warning: the server reported the status of the push but did not end it cleanly: %v\nWhat it runs after a push may not have completed.\n",
			endErr)
	}
	return report, pushErr
}

// waitForEnd reads the response to its end. Past the wait timeout it ends the
// request and gives up.
func (s *receivePackSession) waitForEnd(body io.ReadCloser, abort context.CancelFunc) error {
	ended := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, body)
		ended <- err
	}()
	// Reading the end of a response is what lets its connection be used again.
	defer func() { _ = body.Close() }()

	timer := time.NewTimer(s.waitTimeout)
	defer timer.Stop()
	select {
	case err := <-ended:
		return err
	case <-timer.C:
		abort()
		<-ended
		return fmt.Errorf("%w after %s", errWaitTimeout, s.waitTimeout)
	}
}
