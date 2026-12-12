package httptransport

// go-git configures a copy of its client's *http.Transport for the TLS and proxy
// options of an endpoint, and refuses them with any other kind of client. The
// client which keeps hold of the answer to a push is another kind, so the
// options are applied here, as go-git's plumbing/transport/http does.

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"

	"github.com/go-git/go-git/v5/plumbing/transport"
)

var errNotAnHTTPTransport = errors.New("expected http.DefaultTransport to be of type *http.Transport")

// connectionOptions is how to reach ep, and ep without the options doing so has
// taken care of.
func connectionOptions(ep *transport.Endpoint) (http.RoundTripper, *transport.Endpoint, error) {
	withCertificate := len(ep.ClientCert) > 0 && len(ep.ClientKey) > 0
	if len(ep.ClientCert) == 0 && len(ep.ClientKey) == 0 && len(ep.CaBundle) == 0 && !ep.InsecureSkipTLS && ep.Proxy.URL == "" {
		return http.DefaultTransport, ep, nil
	}
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, nil, errNotAnHTTPTransport
	}
	configured := base.Clone()
	if configured.TLSClientConfig == nil {
		configured.TLSClientConfig = &tls.Config{}
	}
	if withCertificate {
		certificate, err := tls.X509KeyPair(ep.ClientCert, ep.ClientKey)
		if err != nil {
			return nil, nil, err
		}
		configured.TLSClientConfig.Certificates = []tls.Certificate{certificate}
	}
	if len(ep.CaBundle) > 0 {
		authorities, err := x509.SystemCertPool()
		if err != nil {
			return nil, nil, err
		}
		authorities.AppendCertsFromPEM(ep.CaBundle)
		configured.TLSClientConfig.RootCAs = authorities
	}
	if ep.InsecureSkipTLS {
		configured.TLSClientConfig.InsecureSkipVerify = true
	}
	if ep.Proxy.URL != "" {
		proxyURL, err := ep.Proxy.FullURL()
		if err != nil {
			return nil, nil, err
		}
		configured.Proxy = http.ProxyURL(proxyURL)
	}

	remaining := *ep
	remaining.ClientCert, remaining.ClientKey, remaining.CaBundle = nil, nil, nil
	remaining.InsecureSkipTLS = false
	remaining.Proxy = transport.ProxyOptions{}
	return configured, &remaining, nil
}
