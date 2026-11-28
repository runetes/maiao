package sshtransport

// Connecting follows go-git's plumbing/transport/ssh, which exports its
// configuration seams but not the connection itself: a push has to reach a
// server the same way, and fail the same way, as the fetch before it.

import (
	"context"
	"fmt"
	"net"
	"strconv"

	"github.com/go-git/go-git/v5/plumbing/transport"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/net/proxy"
)

// connect opens a connection to the server of ep.
//
// The errors of the SSH handshake are returned as they are: maiao recognises a
// host key problem by their text.
func connect(ep *transport.Endpoint, auth transport.AuthMethod) (*ssh.Client, error) {
	method, err := authMethod(ep, auth)
	if err != nil {
		return nil, err
	}
	config, err := method.ClientConfig()
	if err != nil {
		return nil, err
	}
	address := hostWithPort(ep)
	if config.HostKeyCallback == nil {
		db, err := gitssh.NewKnownHostsDb()
		if err != nil {
			return nil, err
		}
		config.HostKeyCallback = db.HostKeyCallback()
		config.HostKeyAlgorithms = db.HostKeyAlgorithms(address)
	}
	return dial(address, ep.Proxy, config)
}

func authMethod(ep *transport.Endpoint, auth transport.AuthMethod) (gitssh.AuthMethod, error) {
	if auth == nil {
		return gitssh.DefaultAuthBuilder(ep.User)
	}
	method, ok := auth.(gitssh.AuthMethod)
	if !ok {
		return nil, transport.ErrInvalidAuthMethod
	}
	return method, nil
}

// hostWithPort is where to connect: what the ssh configuration says about the
// host when it renames it, and the remote URL otherwise.
func hostWithPort(ep *transport.Endpoint) string {
	port := ep.Port
	if gitssh.DefaultSSHConfig != nil {
		if host := gitssh.DefaultSSHConfig.Get(ep.Host, "Hostname"); host != "" {
			if configured, err := strconv.Atoi(gitssh.DefaultSSHConfig.Get(ep.Host, "Port")); err == nil {
				port = configured
			}
			return net.JoinHostPort(host, strconv.Itoa(port))
		}
	}
	if port <= 0 {
		port = gitssh.DefaultPort
	}
	return net.JoinHostPort(ep.Host, strconv.Itoa(port))
}

// dial connects through the proxy of the endpoint, or the one the environment
// names.
func dial(address string, proxyOptions transport.ProxyOptions, config *ssh.ClientConfig) (*ssh.Client, error) {
	ctx := context.Background()
	if config.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, config.Timeout)
		defer cancel()
	}

	var conn net.Conn
	var err error
	if proxyOptions.URL == "" {
		conn, err = proxy.Dial(ctx, "tcp", address)
	} else {
		conn, err = dialProxy(ctx, address, proxyOptions)
	}
	if err != nil {
		return nil, err
	}

	c, channels, requests, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return ssh.NewClient(c, channels, requests), nil
}

func dialProxy(ctx context.Context, address string, options transport.ProxyOptions) (net.Conn, error) {
	proxyURL, err := options.FullURL()
	if err != nil {
		return nil, err
	}
	dialer, err := proxy.FromURL(proxyURL, proxy.Direct)
	if err != nil {
		return nil, err
	}
	contextDialer, ok := dialer.(proxy.ContextDialer)
	if !ok {
		return nil, fmt.Errorf("expected ssh proxy dialer to dial with a context; got %T", dialer)
	}
	return contextDialer.DialContext(ctx, "tcp", address)
}
