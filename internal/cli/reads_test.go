package cli

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

type fakeLog struct {
	categories []string
	untested   bool
}

func (f *fakeLog) Tested() bool { return !f.untested }

func (f *fakeLog) List(context.Context) ([]router.LogEntry, error) {
	return []router.LogEntry{
		{Time: "10:00", Level: "info", Message: "hello\x1b[2J"},
		{Time: "10:01", Level: "warning", Message: "careful"},
		{Time: "10:02", Level: "critical", Message: "help"},
	}, nil
}

func (f *fakeLog) ListCategory(ctx context.Context, category string) ([]router.LogEntry, error) {
	f.categories = append(f.categories, category)
	return f.List(ctx)
}

func TestLogs(t *testing.T) {
	l := &fakeLog{}
	d := &fakeDriver{extend: func(r *router.Router) { r.System.Log = l }}
	for _, tc := range []struct{ args, want string }{
		{"logs", "TIME   LEVEL     MESSAGE\n10:00  info      hello[2J\n10:01  warning   careful\n10:02  critical  help\n"},
		{"logs --level warn", "TIME   LEVEL     MESSAGE\n10:01  warning   careful\n10:02  critical  help\n"},
		{"logs --level emergency --json", "[]\n"},
		{"logs --category PPP --level crit", "TIME   LEVEL     MESSAGE\n10:02  critical  help\n"},
	} {
		if out, err := runOn(t, d, strings.Fields(tc.args)...); err != nil || out != tc.want {
			t.Errorf("%s: got %q, %v, want %q", tc.args, out, err, tc.want)
		}
	}
	if len(l.categories) != 1 || l.categories[0] != "PPP" {
		t.Errorf("asked for categories %v, want PPP once", l.categories)
	}

	l.untested = true
	if _, err := runOn(t, d, "logs", "--category", "PPP"); err == nil || !strings.Contains(err.Error(), "--allow-untested") || len(l.categories) != 1 {
		t.Errorf("got %v after asking for %v, want a refusal", err, l.categories)
	}
	if _, err := runOn(t, d, "logs", "--category", "PPP", "--allow-untested"); err != nil {
		t.Error(err)
	}

	opened := d.closed
	if _, err := runOn(t, d, "logs", "--level", "loud"); err == nil || d.closed != opened {
		t.Errorf("got %v, want an error before logging in", err)
	}
	d.extend = func(r *router.Router) { r.System.Log = router.ListerFunc[router.LogEntry](l.List) }
	if _, err := runOn(t, d, "logs", "--category", "PPP"); !errors.Is(err, router.ErrUnsupported) {
		t.Errorf("got %v, want ErrUnsupported", err)
	}
}

func TestNoSessions(t *testing.T) {
	d := &fakeDriver{extend: func(r *router.Router) {
		r.NAT.Sessions = router.ListerFunc[router.ClientSessions](func(context.Context) ([]router.ClientSessions, error) { return nil, nil })
	}}
	if out, err := runOn(t, d, "traffic", "sessions", "--json"); err != nil || !strings.HasPrefix(out, "Note: ") || !strings.HasSuffix(out, "[]\n") {
		t.Errorf("got %q, %v, want a note and an empty list", out, err)
	}
}

func TestReadTables(t *testing.T) {
	ip := netip.MustParseAddr
	d := &fakeDriver{extend: func(r *router.Router) {
		r.Network.Routes = router.ListerFunc[router.Route](func(context.Context) ([]router.Route, error) {
			return []router.Route{{Destination: ip("0.0.0.0"), Netmask: ip("0.0.0.0"), Interface: "Internet"}}, nil
		})
		r.NAT.Sessions = router.ListerFunc[router.ClientSessions](func(context.Context) ([]router.ClientSessions, error) {
			return []router.ClientSessions{{Name: "nas", IP: ip("192.168.1.40"), MAC: "02:00:00:00:00:aa", Sessions: 42}}, nil
		})
		r.VoIP.Status = router.ReaderFunc[router.VoIPStatus](func(context.Context) (router.VoIPStatus, error) {
			return router.VoIPStatus{
				Accounts: []router.SIPAccount{{Name: "SIP1", Call: router.Call{Status: "In call", Peer: "600000000", Codec: "G711a"}}},
				Phones:   []router.Phone{{Name: "Phone1", Status: "Off-Hook"}},
			}, nil
		})
	}}
	for args, want := range map[string]string{
		"routes":           "0.0.0.0      0.0.0.0  -        Internet",
		"traffic sessions": "nas   192.168.1.40  02:00:00:00:00:aa  42",
		"voip":             "SIP1 call               In call 600000000 G711a\nPhone1 status           Off-Hook",
	} {
		if out, err := runOn(t, d, strings.Fields(args)...); err != nil || !strings.Contains(out, want) {
			t.Errorf("%s: got %q, %v, want %q", args, out, err, want)
		}
	}
}
