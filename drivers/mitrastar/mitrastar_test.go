package mitrastar

import (
	"context"
	"crypto/md5"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func fixture(t testing.TB, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// saved returns a router that reads anonymised pages. Entries in replace
// override a page by name.
func saved(t *testing.T, replace map[string]string) *router.Router {
	return newRouter(device{profile: gpt2742gx4x5v6, fetch: func(_ context.Context, path string) (string, error) {
		name := strings.TrimPrefix(path, "/cgi-bin/")
		if s, ok := replace[name]; ok {
			return s, nil
		}
		return fixture(t, name+".html"), nil
	}}, nil)
}

func ip(s string) netip.Addr { return netip.MustParseAddr(s) }

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func get[T any](t *testing.T, r router.Reader[T]) T {
	t.Helper()
	v, err := router.Get(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func list[T any](t *testing.T, l router.Lister[T]) []T {
	t.Helper()
	v, err := router.List(t.Context(), l)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestStatus(t *testing.T) {
	s := get(t, saved(t, nil).System.Status)
	cpu, mem := 8, 69
	equal(t, s, router.Status{
		Model: "GPT-2742GX4X5v6", Firmware: "GL_g2.5_100XNT0b23", Serial: "SERIAL123", MAC: "02:00:00:00:00:01",
		UptimeSeconds: 8*86400 + 13*3600 + 29*60, CPUPercent: &cpu, MemoryPercent: &mem,
		Optical: &router.Optical{RxPowerDBm: -18.24, TxPowerDBm: 2.31, TemperatureC: 48.5, VoltageV: 3.29,
			UptimeSeconds: 8*86400 + 13*3600 + 27*60 + 42},
		Ports: []router.Port{{Name: "LAN1", Up: true, Rate: "1000M/Full"}, {Name: "LAN2", Up: true, Rate: "1000M/Full"},
			{Name: "LAN3"}, {Name: "LAN4", Up: true, Rate: "1000M/Full"}},
	})
}

func TestNetwork(t *testing.T) {
	r := saved(t, nil)
	up := true
	equal(t, list(t, r.Network.WAN), []router.WAN{
		{Name: "Internet", Enabled: true, Up: &up, Encapsulation: "PPPoE", VLAN: 6, NAT: true, IP: ip("203.0.113.1")},
		{Name: "VoIP_interface", Enabled: true, Up: &up, Encapsulation: "IPoE", VLAN: 3, NAT: true, IP: ip("203.0.113.2")},
		{Name: "IPTV_interface", Enabled: true, Encapsulation: "IPoE", VLAN: 2, NAT: true, IP: ip("203.0.113.3")},
	})
	equal(t, get(t, r.Network.LAN), router.LAN{
		IP: ip("192.168.1.1"), Netmask: ip("255.255.255.0"), DHCP: true,
		PoolStart: ip("192.168.1.33"), PoolEnd: ip("192.168.1.133"),
		LeaseTime: router.Duration(12 * time.Hour), DNSMode: router.DNSManual, DNS: []netip.Addr{ip("192.168.1.53")},
	})

	clients := list(t, r.Network.Clients)
	if len(clients) != 16 {
		t.Errorf("got %d clients, want 16", len(clients))
	}
	equal(t, clients[:2], []router.Client{
		{Name: "device-1", MAC: "02:00:00:00:00:11", IP: ip("192.168.1.101")},
		{MAC: "02:00:00:00:00:12", IP: ip("192.168.1.102")},
	})

	traffic := list(t, r.Network.Traffic)
	if len(traffic) != 7 {
		t.Fatalf("got %d interfaces, want 7", len(traffic))
	}
	equal(t, traffic[0], router.Traffic{Interface: "Internet", SentBytes: 5000000000, ReceivedBytes: 90000000000})
	equal(t, traffic[3], router.Traffic{Interface: "LAN1", SentBytes: 1001, ReceivedBytes: 2001})
}

func TestWiFi(t *testing.T) {
	r := saved(t, nil)
	equal(t, list(t, r.WiFi.Radios), []router.Radio{
		{Name: "wlan", Band: router.Band24, Enabled: true, Channel: 11, Mode: "11axng", MAC: "02:00:00:00:00:02"},
		{Name: "wlan5", Band: router.Band5, Enabled: true, Channel: 100, MAC: "02:00:00:00:00:03"},
	})
	equal(t, list(t, r.WiFi.Networks), []router.WiFiNetwork{
		{ID: "wlan-0", SSID: "HomeNet", Radio: "wlan", Band: router.Band24, Enabled: true, Security: "WPA2PSK"},
		{ID: "wlan-1", SSID: "Guest1", Radio: "wlan", Band: router.Band24, Security: "WPA2PSK"},
		{ID: "wlan-2", SSID: "Guest2", Radio: "wlan", Band: router.Band24, Security: "WPA2PSK"},
		{ID: "wlan5-0", SSID: "HomeNet", Radio: "wlan5", Band: router.Band5, Enabled: true, Security: "WPA2PSK"},
		{ID: "wlan5-1", SSID: "Guest1", Radio: "wlan5", Band: router.Band5, Enabled: true, Security: "WPA2PSK"},
		{ID: "wlan5-2", SSID: "Guest2", Radio: "wlan5", Band: router.Band5, Security: "WPA2PSK"},
	})
	stations := list(t, r.WiFi.Stations)
	if len(stations) != 4 {
		t.Fatalf("got %d stations, want 4", len(stations))
	}
	equal(t, stations[0], router.Station{MAC: "02:00:00:00:00:21", IP: ip("192.168.1.151"), SSID: "HomeNet", Radio: "wlan", Band: router.Band24, RateMbps: 72, RSSIDBm: -51})
	equal(t, stations[3], router.Station{MAC: "02:00:00:00:00:21", IP: ip("192.168.1.151"), SSID: "HomeNet", Radio: "wlan5", Band: router.Band5, RateMbps: 433, RSSIDBm: -51})
}

// Data from several pages must not lose the part of a page that changed alone.
func TestOneChangedPageFails(t *testing.T) {
	for page, read := range map[string]func(context.Context, *router.Router) error{
		"traffic_wan_frame2.cgi": readTraffic,
		"traffic_lan_frame.cgi":  readTraffic,
		"wlan_moreAP.cgi":        readNetworks,
		"wlan5_moreAP.cgi":       readNetworks,
	} {
		err := read(t.Context(), saved(t, map[string]string{page: "<html></html>"}))
		if err == nil || !strings.Contains(err.Error(), page) {
			t.Errorf("%s: got %v, want an error about the page", page, err)
		}
	}
}

func readTraffic(ctx context.Context, r *router.Router) error {
	_, err := r.Network.Traffic.List(ctx)
	return err
}

func readNetworks(ctx context.Context, r *router.Router) error {
	_, err := r.WiFi.Networks.List(ctx)
	return err
}

// fakeRouter imitates the login protocol and serves the saved pages.
type fakeRouter struct {
	t        testing.TB
	password string
	replace  *strings.Replacer // changes the saved pages
	attempts int               // to log in
	expired  bool
	session  int // the number of the last one, or 0 if it ended
	logins   int
	rules    *fakeRules
	leases   *fakeLeases
	settings *fakeSettings
	nat      *fakeNAT
	triggers *fakeTriggers
	forms    *fakeForms
	security *fakeSecurity
	dialogs  *fakeDialogs
	wan      *fakeWAN
	lan      map[string]*fakeForm // by page
	names    *fakeNames
}

const password = "s3cret"

func newFakeRouter(t testing.TB) *fakeRouter {
	return &fakeRouter{
		t:        t,
		password: password,
		replace:  strings.NewReplacer(),
		rules:    newFakeRules(),
		leases:   newFakeLeases(),
		settings: newFakeSettings(t),
		triggers: newFakeTriggers(),
		nat:      newFakeNAT(),
		forms:    newFakeForms(t),
		security: newFakeSecurity(t),
		dialogs:  newFakeDialogs(t),
		wan:      newFakeWAN(t),
		lan:      newLANForms(t),
		names:    &fakeNames{names: map[string]string{}},
	}
}

func (f *fakeRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Referer(), "http://"+r.Host) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	ck, _ := r.Cookie(sessionCookie)
	switch {
	case kind(r) == drivertest.Login:
		f.attempts++
		if r.FormValue("syspasswd") != fmt.Sprintf("%x", md5.Sum([]byte(f.password+":4044247a"))) {
			fmt.Fprint(w, `window.parent.location.href="/cgi-bin/logIn_mhs_pw_error.cgi";`)
			return
		}
		f.logins++
		f.session = f.logins
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: strconv.Itoa(f.session), Path: "/"})
	case r.URL.Path == loginPath:
		f.replace.WriteString(w, fixture(f.t, "login.html"))
	case ck == nil || f.expired || ck.Value != strconv.Itoa(f.session):
		http.Redirect(w, r, "/cgi-bin/logIn_mhs.cgi", http.StatusFound)
	case r.URL.Path == logoutPath:
	case r.URL.Path == "/cgi-bin/"+forwardsPage:
		f.rules.serve(w, r)
	case f.leases.serves(r.URL.Path):
		f.leases.serve(w, r)
	case f.settings.serves(r.URL.Path):
		f.settings.serve(w, r)
	case f.nat.serves(r.URL.Path):
		f.nat.serve(f.t, w, r)
	case f.triggers.serves(r.URL.Path):
		f.triggers.serve(f.t, w, r)
	case f.forms.serves(r.URL.Path):
		f.forms.serve(w, r)
	case f.security.serves(r.URL.Path):
		f.security.serve(w, r)
	case f.dialogs.serves(r.URL.Path):
		f.dialogs.serve(w, r)
	case f.wan.serves(r):
		f.wan.serve(w, r)
	case r.URL.Path == "/cgi-bin/"+mapPage:
		f.names.post(r)
	case r.URL.Path == "/cgi-bin/connection_table_list.cgi":
		fmt.Fprint(w, f.names.table(fixture(f.t, "connection_table_list.cgi.html")))
	case f.lan[path.Base(r.URL.Path)] != nil:
		f.lan[path.Base(r.URL.Path)].serve(w, r)
	default:
		f.replace.WriteString(w, fixture(f.t, strings.TrimPrefix(r.URL.Path, "/cgi-bin/")+".html"))
	}
}

func kind(r *http.Request) drivertest.Kind {
	switch {
	case r.URL.Path == loginPath && r.Method == http.MethodPost:
		return drivertest.Login
	case r.URL.Path == logoutPath:
		return drivertest.Logout
	case r.Method == http.MethodGet:
		return drivertest.Read
	}
	return drivertest.Write
}

// open logs in to f.
func open(t *testing.T, f *fakeRouter) *router.Router {
	t.Helper()
	return openAt(t, f)
}

func openAt(t *testing.T, f http.Handler) *router.Router {
	t.Helper()
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	r, err := Driver{}.Open(t.Context(), s.URL, router.Credentials{Password: password})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

var suite = drivertest.Suite{
	Driver: Driver{},
	New: func(t testing.TB) drivertest.Fake {
		f := newFakeRouter(t)
		f.rules.upnp = "80|console|UDP|192.168.1.70|3074|3074|3074|3074|Yes"
		return drivertest.Fake{
			Handler:    f,
			Kind:       kind,
			Expire:     func() { f.expired = true },
			EndSession: func() { f.session = 0 },
			IgnoreWrites: func() {
				f.rules.ignore = true
				f.leases.ignore = true
				f.settings.ignore = true
				f.triggers.ignore = true
				f.nat.ignore = true
				f.forms.ignore = true
				f.security.ignore = true
				f.dialogs.ignore = true
				f.wan.ignore = true
				f.names.ignore = true
				for _, form := range f.lan {
					form.ignore = true
				}
			},
		}
	},
	Credentials: router.Credentials{Password: password},
	Identity:    router.Identity{Driver: "mitrastar", Vendor: "MitraStar", Model: "GPT-2742GX4X5 v6", Tested: true},
	Expired:     errExpired,
}

func TestDriver(t *testing.T) { drivertest.Run(t, suite) }
