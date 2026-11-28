// Package sshtransport is go-git's SSH transport with a push which lets the
// server finish.
//
// git reports a push successful before it runs post-receive, which is where a
// forge records the branches pushed, and a forge ties the process serving the
// push to the SSH session. go-git closes the session as soon as it has read that
// report, so the forge kills the process: the branch is in git and unknown to the
// forge. Here the session is read to its end, and the command waited for, before
// anything is closed.
//
// go-git offers no hook between reading the report and closing, so the whole
// receive-pack session is implemented here, on go-git's packet code. Fetching is
// go-git's own.
package sshtransport

import (
	"time"

	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
)

// DefaultWaitTimeout bounds how long a push waits for the server to end the
// session.
const DefaultWaitTimeout = 5 * time.Minute

// Transport is the SSH transport. The zero value waits DefaultWaitTimeout.
type Transport struct {
	// WaitTimeout bounds how long a push waits for the server to end the session
	// once the server has everything it needs from the client.
	WaitTimeout time.Duration
}

var _ transport.Transport = &Transport{}

// Install makes go-git use this transport for every SSH remote.
func Install() {
	client.InstallProtocol("ssh", &Transport{})
}

// NewUploadPackSession fetches the way go-git does.
func (t *Transport) NewUploadPackSession(ep *transport.Endpoint, auth transport.AuthMethod) (transport.UploadPackSession, error) {
	return gitssh.DefaultClient.NewUploadPackSession(ep, auth)
}

// NewReceivePackSession connects to ep and starts git-receive-pack there.
func (t *Transport) NewReceivePackSession(ep *transport.Endpoint, auth transport.AuthMethod) (transport.ReceivePackSession, error) {
	timeout := t.WaitTimeout
	if timeout <= 0 {
		timeout = DefaultWaitTimeout
	}
	return newReceivePackSession(ep, auth, timeout)
}
