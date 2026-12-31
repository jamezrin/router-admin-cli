package mitrastar

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"regexp"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

// newTransport returns a transport that understands the pages whose headers the
// router does not end well: gponPassword.cgi and firewareUpgrade.cgi have no
// blank line before the HTML, and that of qos_shaper.cgi has a space. Browsers
// accept them, but net/http does not.
func newTransport(e router.Endpoint) (*http.Transport, error) {
	t, err := e.Transport()
	if err != nil {
		return nil, err
	}
	t.ForceAttemptHTTP2 = false // fixHeaders reads lines of text
	// Each connection then has a single answer, so only its start needs a fix.
	t.DisableKeepAlives = true
	dial := t.DialContext
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return fixHeaders(dial(ctx, network, addr))
	}
	t.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return fixHeaders((&tls.Dialer{Config: t.TLSClientConfig}).DialContext(ctx, network, addr))
	}
	return t, nil
}

func fixHeaders(c net.Conn, err error) (net.Conn, error) {
	if err != nil {
		return nil, err
	}
	return &headerFixer{Conn: c, r: bufio.NewReader(c)}, nil
}

// headerFixer ends the headers of the first answer with a blank line.
type headerFixer struct {
	net.Conn
	r    *bufio.Reader
	line bytes.Buffer // read, but not returned yet
	// started and body say whether the status line and the headers are over.
	started, body bool
}

var headerRe = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+:")

func (h *headerFixer) Read(b []byte) (int, error) {
	if h.line.Len() == 0 {
		if h.body {
			return h.r.Read(b)
		}
		line, err := h.r.ReadString('\n')
		switch {
		case strings.TrimSpace(line) == "" && err == nil:
			line, h.body = "\r\n", true
		case h.started && line != "" && !headerRe.MatchString(line):
			line, h.body = "\r\n"+line, true
		}
		h.started = true
		if line == "" {
			return 0, err
		}
		// An error comes back on the next read.
		h.line.WriteString(line)
	}
	return h.line.Read(b)
}
