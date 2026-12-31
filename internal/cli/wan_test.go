package cli

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// wanFakeSetting is a setting kept in memory.
type wanFakeSetting[T any] struct {
	value  T
	writes int
}

func (s *wanFakeSetting[T]) Get(context.Context) (T, error) { return s.value, nil }

func (s *wanFakeSetting[T]) Check(context.Context, router.Edit[T]) error { return nil }

func (s *wanFakeSetting[T]) Apply(_ context.Context, e router.Edit[T]) error {
	s.value = *e.After
	s.writes++
	return nil
}

// fakeConnection is a list with one connection.
type fakeConnection struct {
	wanFakeSetting[router.WANConnection]
}

func (f *fakeConnection) List(context.Context) ([]router.WANConnection, error) {
	return []router.WANConnection{f.value}, nil
}

type fakeReconnect struct{ names []string }

func (*fakeReconnect) Check(context.Context, router.WANReconnect) error { return nil }

func (f *fakeReconnect) Run(_ context.Context, in router.WANReconnect, emit func(router.WANReconnected)) error {
	f.names = append(f.names, in.Name)
	emit(router.WANReconnected{Name: "Internet", Before: netip.MustParseAddr("203.0.113.1"), After: netip.MustParseAddr("203.0.113.2")})
	return nil
}

// fakeWAN has the features about the Internet connection.
type fakeWAN struct {
	*fakeDriver
	connection fakeConnection
	reconnect  fakeReconnect
	ddns       wanFakeSetting[router.DynamicDNS]
	tunnel     wanFakeSetting[router.Tunnel]
}

func (f *fakeWAN) Open(ctx context.Context, e router.Endpoint, c router.Credentials) (*router.Router, error) {
	r, err := f.fakeDriver.Open(ctx, e, c)
	r.Network.WANConnections = &f.connection
	r.Network.WANReconnect = &f.reconnect
	r.Network.DDNS = &f.ddns
	r.Network.Tunnel = &f.tunnel
	return r, err
}

var testConnection = router.WANConnection{
	ID: "1", Name: "Internet", Enabled: true, Encapsulation: "PPPoE", VLAN: 6, Priority: 1, MTU: 1492, MRU: 1492,
	IPVersion: router.DualStack, NAT: router.NATOn, Username: "me", Password: router.NewSecret("hunter2"),
}

func newFakeWAN() *fakeWAN {
	f := &fakeWAN{fakeDriver: &fakeDriver{}}
	f.connection.value = testConnection
	f.tunnel.value = router.Tunnel{Enabled: true, Name: "home", Type: router.Tunnel6to4}
	return f
}

func TestWANShow(t *testing.T) {
	out, err := runWith(t, newFakeWAN(), "wan", "show", "internet")
	if err != nil || strings.Contains(out, "hunter2") || !strings.Contains(out, "6 priority 1") {
		t.Errorf("got %q, %v", out, err)
	}
	if out, err = runWith(t, newFakeWAN(), "wan", "show", "internet", "--show-secrets"); err != nil || !strings.Contains(out, "hunter2") {
		t.Errorf("got %q, %v", out, err)
	}
	if _, err = runWith(t, newFakeWAN(), "wan", "show", "phone"); err == nil {
		t.Error("no error for an unknown connection")
	}
}

func TestWANEdit(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := testConnection
	want.VLAN, want.Priority, want.MTU, want.NAT, want.IPVersion = 0, 0, 1400, router.NATOff, router.IPv4Only
	want.DNS1, want.DNS2 = netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
	want.Password = router.NewSecret("new")
	f := newFakeWAN()
	out, err := runWith(t, f, "wan", "edit", "internet", "--vlan", "0", "--mtu", "1400", "--nat", "off", "--ip-version", "ipv4",
		"--dns", "192.0.2.1,192.0.2.2", "--ppp-password-file", secret, "--yes")
	if err != nil || f.connection.value != want {
		t.Errorf("got %+v, %v, want %+v", f.connection.value, err, want)
	}
	if f.password != "from file" || !strings.Contains(out, "* password changed") {
		t.Errorf("logged in with %q and printed %q", f.password, out)
	}
	if _, err := runWith(t, f, "wan", "disable", "Internet", "--yes"); err != nil || f.connection.value.Enabled {
		t.Errorf("got %+v, %v", f.connection.value, err)
	}
}

func TestWANEditRefuses(t *testing.T) {
	for _, args := range [][]string{
		{"--dns", "192.0.2.1"}, {"--nat", "full"}, {}, {"--mtu", "x"},
	} {
		f := newFakeWAN()
		if _, err := runWith(t, f, append([]string{"wan", "edit", "Internet", "--yes"}, args...)...); err == nil || f.connection.writes != 0 {
			t.Errorf("%v: got %v after %d writes", args, err, f.connection.writes)
		}
	}
}

func TestWANReconnect(t *testing.T) {
	f := newFakeWAN()
	if _, err := runWith(t, f, "wan", "reconnect"); err == nil || len(f.reconnect.names) != 0 {
		t.Errorf("reconnected without asking: %v", err)
	}
	out, err := runWith(t, f, "wan", "reconnect", "Internet", "--yes")
	if err != nil || !strings.Contains(out, "its address was 203.0.113.1 and now is 203.0.113.2") || len(f.reconnect.names) != 1 {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestDDNSSet(t *testing.T) {
	f := newFakeWAN()
	f.ddns.value = router.DynamicDNS{Provider: "a.example", Hostname: "old", Username: "me", Password: router.NewSecret("hunter2")}
	want := f.ddns.value
	want.Hostname, want.IPv6 = "new", true
	if _, err := runWith(t, f, "ddns", "set", "--hostname", "new", "--ipv6", "-y"); err != nil || f.ddns.value != want {
		t.Errorf("got %+v, %v", f.ddns.value, err)
	}
	if _, err := runWith(t, f, "ddns", "on", "-y"); err != nil || !f.ddns.value.Enabled {
		t.Errorf("got %+v, %v", f.ddns.value, err)
	}
	if out, err := runWith(t, f, "ddns"); err != nil || strings.Contains(out, "hunter2") {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestTunnelSet(t *testing.T) {
	f := newFakeWAN()
	steps := []struct {
		args []string
		want router.Tunnel
	}{
		{[]string{"set", "--type", "6rd"}, router.Tunnel{Enabled: true, Name: "home", Type: router.Tunnel6rd, Automatic: true}},
		{[]string{"set", "--prefix", "2001:db8::/32", "--relay", "192.0.2.1"}, router.Tunnel{Enabled: true, Name: "home", Type: router.Tunnel6rd,
			Prefix: netip.MustParsePrefix("2001:db8::/32"), Relay: netip.MustParseAddr("192.0.2.1")}},
		{[]string{"set", "--type", "ds-lite", "--remote", "2001:db8::1"}, router.Tunnel{Enabled: true, Name: "home", Type: router.TunnelDSLite, Remote: netip.MustParseAddr("2001:db8::1")}},
		{[]string{"off"}, router.Tunnel{Name: "home", Type: router.TunnelDSLite, Remote: netip.MustParseAddr("2001:db8::1")}},
	}
	for _, s := range steps {
		if _, err := runWith(t, f, append(append([]string{"wan", "tunnel"}, s.args...), "--yes")...); err != nil || f.tunnel.value != s.want {
			t.Errorf("%v: got %+v, %v, want %+v", s.args, f.tunnel.value, err, s.want)
		}
	}
}
