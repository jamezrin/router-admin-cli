package mitrastar

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

func TestPagesWithBadHeaders(t *testing.T) {
	const head = "HTTP/1.1 200 OK\r\nContent-type: text/html\r\nX-Frame-Options: sameorigin\r\n"
	const page = "<html>\n\n<p>two</p>\n</html>"
	for name, answer := range map[string]string{
		"good":              head + "\r\n" + page,
		"byte order mark":   head + "\ufeff" + page,
		"no blank line":     head + page,
		"space in the line": head + " \r\n" + page,
		"only line feeds":   strings.ReplaceAll(head, "\r", "") + "\n" + page,
	} {
		t.Run(name, func(t *testing.T) {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			go func() {
				for {
					conn, err := l.Accept()
					if err != nil {
						return
					}
					_, _ = conn.Read(make([]byte, 4096))
					_, _ = io.WriteString(conn, answer)
					conn.Close()
				}
			}()
			c, err := newClient(router.Endpoint{URL: "http://" + l.Addr().String()})
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if got, err := c.get(context.Background(), "/"); err != nil || strings.TrimPrefix(got, "\ufeff") != page {
					t.Errorf("got %q, %v", got, err)
				}
			}
		})
	}
}
