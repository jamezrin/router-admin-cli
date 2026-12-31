package openwrt

import (
	"errors"
	"maps"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func ports(from, to uint16) router.PortRange { return router.PortRange{From: from, To: to} }

var (
	web = router.PortForward{ID: "cfg0e3837", Name: "web", Protocol: router.TCP, Target: ip("192.168.1.50"),
		External: ports(443, 443), Internal: ports(8443, 8443), Enabled: true, Restriction: "src_ip 198.51.100.0/24"}
	game = router.PortForward{ID: "game", Name: "game", Protocol: router.TCPUDP, Target: ip("192.168.1.60"),
		External: ports(7000, 7010), Internal: ports(7000, 7010)}
	ssh = router.PortForward{ID: "cfg103837", Name: "ssh", Protocol: router.TCP, Target: ip("192.168.1.50"),
		External: ports(2222, 2222), Internal: ports(22, 22), Enabled: true}
	newRule = router.PortForward{Name: "new", Protocol: router.UDP, Target: ip("192.168.1.70"),
		External: ports(53, 53), Internal: ports(5353, 5353), Enabled: true}
)

// edited returns the edit that changes v with f.
func edited[T any](v T, f func(*T)) router.Edit[T] {
	after := v
	f(&after)
	return router.Edit[T]{Before: &v, After: &after}
}

func pickPorts(r *router.Router) router.Lister[router.PortForward] { return r.NAT.Forwards }

func TestPortForwards(t *testing.T) {
	// The redirect that changes the source is not a port forward.
	equal(t, list(t, open(t, newFakeRouter(t)).NAT.Forwards), []router.PortForward{web, game, ssh})
}

func TestEditPorts(t *testing.T) {
	refuse := func(e router.Edit[router.PortForward], want string) drivertest.Refusal[router.PortForward] {
		return drivertest.Refusal[router.PortForward]{Edit: e, Want: want}
	}
	add := func(f func(*router.PortForward)) router.Edit[router.PortForward] {
		e := edited(newRule, f)
		e.Before = nil
		return e
	}
	gone := ssh
	gone.Target = ip("192.168.1.99")
	drivertest.RunEditor(t, suite, pickPorts, drivertest.Edits[router.PortForward]{
		Valid: map[string]router.Edit[router.PortForward]{
			"add":     {After: &newRule},
			"remove":  {Before: &web},
			"enable":  edited(game, func(p *router.PortForward) { p.Enabled = true }),
			"disable": edited(web, func(p *router.PortForward) { p.Enabled = false }),
			"change": edited(ssh, func(p *router.PortForward) {
				p.Name, p.Protocol, p.Target, p.External, p.Internal = "all", router.TCPUDP, ip("192.168.1.9"), ports(1, 5), ports(1, 5)
			}),
		},
		Stale: router.Edit[router.PortForward]{Before: &gone, After: &ssh},
		Refused: map[string]drivertest.Refusal[router.PortForward]{
			"nothing":       refuse(router.Edit[router.PortForward]{}, "empty edit"),
			"quote":         refuse(add(func(p *router.PortForward) { p.Name = `a"b` }), "name must have"),
			"protocol":      refuse(add(func(p *router.PortForward) { p.Protocol = "GRE" }), "unknown protocol"),
			"IPv6":          refuse(add(func(p *router.PortForward) { p.Target = ip("2001:db8::1") }), "must be an IPv4"),
			"other network": refuse(add(func(p *router.PortForward) { p.Target = ip("203.0.113.9") }), "not in a local network"),
			"router":        refuse(add(func(p *router.PortForward) { p.Target = ip("192.168.1.1") }), "the router itself"),
			"broadcast":     refuse(add(func(p *router.PortForward) { p.Target = ip("192.168.1.255") }), "not the address of a device"),
			"no port":       refuse(add(func(p *router.PortForward) { p.External = ports(0, 0) }), "invalid port range"),
			"moved range":   refuse(add(func(p *router.PortForward) { p.External, p.Internal = ports(1, 3), ports(11, 13) }), "cannot move a range"),
			"used port":     refuse(add(func(p *router.PortForward) { p.Protocol, p.External = router.TCPUDP, ports(2000, 3000) }), `used by rule "ssh"`),
			"restriction":   refuse(edited(web, func(p *router.PortForward) { p.Restriction = "" }), "restriction"),
		},
	})
}

// Only the options that differ are written, and the rest stay as they were.
func TestPortOptions(t *testing.T) {
	for name, c := range map[string]struct {
		edit    router.Edit[router.PortForward]
		section string
		want    options // that differ
	}{
		"add": {router.Edit[router.PortForward]{After: &newRule}, "new", options{
			".type": "redirect", ".anonymous": true, "name": "new", "target": "DNAT", "src": "wan", "dest": "lan", "proto": []any{"udp"},
			"src_dport": "53", "dest_ip": "192.168.1.70", "dest_port": "5353"}},
		"disable":       {edited(web, func(p *router.PortForward) { p.Enabled = false }), "web", options{"enabled": "0"}},
		"external port": {edited(web, func(p *router.PortForward) { p.External = ports(444, 444) }), "web", options{"src_dport": "444"}},
		"target":        {edited(web, func(p *router.PortForward) { p.Target = ip("192.168.1.9") }), "web", options{"dest_ip": "192.168.1.9"}},
		// This rule has no dest_port: it follows the external ports.
		"both ranges": {edited(game, func(p *router.PortForward) { p.External, p.Internal = ports(1, 9), ports(1, 9) }), "game", options{"src_dport": "1-9"}},
		"external range": {edited(game, func(p *router.PortForward) { p.External, p.Internal = ports(1, 9), ports(80, 80) }), "game",
			options{"src_dport": "1-9", "dest_port": "80"}},
	} {
		f := newFakeRouter(t)
		want := options{}
		if c.edit.Before != nil {
			want = maps.Clone(f.section("firewall", c.section))
		}
		maps.Copy(want, c.want)
		ed, err := router.Editable(open(t, f).NAT.Forwards)
		if err != nil {
			t.Fatal(err)
		}
		if err := router.Save(t.Context(), ed, c.edit); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		equal(t, f.section("firewall", c.section), want)
	}
}

func TestParseRule(t *testing.T) {
	for name, c := range map[string]struct {
		options options
		want    router.PortForward
		fails   bool
	}{
		"all ports": {options: options{"proto": []any{"tcp"}, "dest_ip": "192.168.1.9"},
			want: router.PortForward{Protocol: router.TCP, Target: ip("192.168.1.9"), External: allPorts, Internal: allPorts, Enabled: true}},
		"to the router": {options: options{"src_dport": "8080:8081", "dest_port": "80", "proto": "6 17"},
			want: router.PortForward{Protocol: router.TCPUDP, External: ports(8080, 8081), Internal: ports(80, 80), Enabled: true}},
		"without ports": {options: options{"proto": "gre", "dest_ip": "192.168.1.9/32"},
			want: router.PortForward{Protocol: "GRE", Target: ip("192.168.1.9"), Enabled: true}},
		"zone": {options: options{"src": "vpn", "proto": "udp", "src_dport": "9", "enabled": "off", "weekdays": "Mon Tue"},
			want: router.PortForward{Protocol: router.UDP, External: ports(9, 9), Internal: ports(9, 9), Restriction: "only from zone vpn, weekdays Mon Tue"}},
		"all but a port": {options: options{"src_dport": "!22"}, fails: true},
		"many targets":   {options: options{"dest_ip": "192.168.1.0/24"}, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRouter(t)
			s := options{".type": "redirect", ".name": "rule", "src": "wan"}
			maps.Copy(s, c.options)
			f.saved["firewall"] = append(f.saved["firewall"], s)
			got, err := open(t, f).NAT.Forwards.List(t.Context())
			if c.fails {
				if err == nil {
					t.Errorf("no error: %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			c.want.ID = "rule"
			equal(t, got[len(got)-1], c.want)
		})
	}
}

// The router undoes a change that is not confirmed, so the driver must not take
// it for a good one.
func TestConfirm(t *testing.T) {
	const lost = -1
	for name, c := range map[string]struct {
		intercept func(f *fakeRouter, name string, attempt int) (bool, int)
		wantErr   bool
	}{
		"the first attempt is lost on the way": {func(_ *fakeRouter, name string, n int) (bool, int) {
			return name == "uci confirm" && n == 1, lost
		}, false},
		"the first answer is lost": {func(f *fakeRouter, name string, n int) (bool, int) {
			if name == "uci confirm" && n == 1 {
				f.pending = false
				return true, lost
			}
			return false, 0
		}, false},
		"too late": {func(f *fakeRouter, name string, n int) (bool, int) {
			if name == "uci confirm" && n == 1 {
				f.undo()
				return true, lost
			}
			return false, 0
		}, true},
		"the change never arrives": {func(_ *fakeRouter, name string, _ int) (bool, int) {
			return name == "uci apply", lost
		}, true},
		"another change is pending": {func(_ *fakeRouter, name string, _ int) (bool, int) {
			return name == "uci apply", int(statusPermissionDenied)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRouter(t)
			attempts := map[string]int{}
			f.intercept = func(name string) (bool, int) {
				attempts[name]++
				return c.intercept(f, name, attempts[name])
			}
			ed, _ := router.Editable(open(t, f).NAT.Forwards)
			err := router.Save(t.Context(), ed, router.Edit[router.PortForward]{After: &newRule})
			if (err != nil) != c.wantErr {
				t.Errorf("got %v", err)
			}
			f.mu.Lock()
			applied := attempts["uci apply"]
			f.mu.Unlock()
			if applied != 1 {
				t.Errorf("applied %d times", applied)
			}
			if c.wantErr {
				// What is left staged must not go along with another change.
				err := router.Save(t.Context(), ed, router.Edit[router.PortForward]{Before: &ssh})
				if err == nil || errors.Is(err, router.ErrReverting) {
					t.Errorf("a second change: got %v", err)
				}
			}
		})
	}
}
