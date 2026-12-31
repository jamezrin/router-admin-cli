package mitrastar

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

func fixture(t *testing.T, name string) string {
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
	return newRouter(func(_ context.Context, path string) (string, error) {
		name := strings.TrimPrefix(path, "/cgi-bin/")
		if s, ok := replace[name]; ok {
			return s, nil
		}
		return fixture(t, name+".html"), nil
	}, nil)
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
		Model: "GPT-2742GX4X5v6", Firmware: "GL_test_firmware", Serial: "SERIAL123", MAC: "02:00:00:00:00:01",
		UptimeSeconds: 8*86400 + 13*3600 + 29*60, CPUPercent: &cpu, MemoryPercent: &mem,
		Optical: &router.Optical{RxPowerDBm: -18.24, TxPowerDBm: 2.31, TemperatureC: 48.5, VoltageV: 3.29,
			UptimeSeconds: 8*86400 + 13*3600 + 27*60 + 42},
		Ports: []router.Port{{Name: "LAN1", Up: true, Rate: "1000M/Full"}, {Name: "LAN2", Up: true, Rate: "1000M/Full"},
			{Name: "LAN3"}, {Name: "LAN4", Up: true, Rate: "1000M/Full"}},
	})
}

func TestNetwork(t *testing.T) {
	r := saved(t, nil)
	equal(t, list(t, r.Network.WAN), []router.WAN{
		{Name: "Internet", Enabled: true, Encapsulation: "PPPoE", VLAN: 6, NAT: true, IP: ip("203.0.113.1")},
		{Name: "VoIP_interface", Enabled: true, Encapsulation: "IPoE", VLAN: 3, NAT: true, IP: ip("203.0.113.2")},
		{Name: "IPTV_interface", Enabled: true, Encapsulation: "IPoE", VLAN: 2, NAT: true, IP: ip("203.0.113.3")},
	})
	equal(t, get(t, r.Network.LAN), router.LAN{
		IP: ip("192.168.1.1"), Netmask: ip("255.255.255.0"), DHCP: true,
		PoolStart: ip("192.168.1.33"), PoolEnd: ip("192.168.1.133"), DNS: []netip.Addr{ip("192.168.1.53")},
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

func TestLeases(t *testing.T) {
	if got := list(t, saved(t, nil).Network.Leases); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
	// Assumed from the header, as no router with leases was available.
	page := `<table><tr><td></td><td><span id="StaticDHCP_Status_text"></span></td><td><span id="StaticDHCP_MACAddr_text"></span></td><td></td><td></td></tr>
		<tr><td>1</td><td><img src="/html/images/i_active_on.gif"></td><td>02:00:00:00:00:AA</td><td>192.168.1.9</td><td></td></tr></table>`
	equal(t, list(t, saved(t, map[string]string{"dhcp_static_list.cgi": page}).Network.Leases),
		[]router.StaticLease{{MAC: "02:00:00:00:00:aa", IP: ip("192.168.1.9"), Enabled: true}})
}

func TestWiFi(t *testing.T) {
	r := saved(t, nil)
	equal(t, list(t, r.WiFi.Radios), []router.Radio{
		{Band: router.Band24, Enabled: true, Channel: 11, Mode: "11axng", MAC: "02:00:00:00:00:02"},
		{Band: router.Band5, Enabled: true, Channel: 100, MAC: "02:00:00:00:00:03"},
	})
	equal(t, list(t, r.WiFi.Networks), []router.WiFiNetwork{
		{SSID: "HomeNet", Band: router.Band24, Enabled: true, Security: "WPA2PSK"},
		{SSID: "Guest1", Band: router.Band24, Security: "WPA2PSK"},
		{SSID: "Guest2", Band: router.Band24, Security: "WPA2PSK"},
		{SSID: "HomeNet", Band: router.Band5, Enabled: true, Security: "WPA2PSK"},
		{SSID: "Guest1", Band: router.Band5, Enabled: true, Security: "WPA2PSK"},
		{SSID: "Guest2", Band: router.Band5, Security: "WPA2PSK"},
	})
	stations := list(t, r.WiFi.Stations)
	if len(stations) != 4 {
		t.Fatalf("got %d stations, want 4", len(stations))
	}
	equal(t, stations[0], router.Station{MAC: "02:00:00:00:00:21", IP: ip("192.168.1.151"), SSID: "HomeNet", Band: router.Band24, RateMbps: 72, RSSIDBm: -51})
	equal(t, stations[3], router.Station{MAC: "02:00:00:00:00:21", IP: ip("192.168.1.151"), SSID: "HomeNet", Band: router.Band5, RateMbps: 433, RSSIDBm: -51})
}

func TestForwards(t *testing.T) {
	equal(t, list(t, saved(t, nil).NAT.Forwards), []router.PortForward{
		{Name: "web", Protocol: "TCP", Target: ip("192.168.1.50"), External: router.PortRange{From: 443, To: 443}, Internal: router.PortRange{From: 8443, To: 8443}, Enabled: true},
		{Name: "game", Protocol: "UDP", Target: ip("192.168.1.51"), External: router.PortRange{From: 7000, To: 7010}, Internal: router.PortRange{From: 7000, To: 7010}},
	})
	none := saved(t, map[string]string{"applications.cgi": `parsePortMapping = '';`})
	if got := list(t, none.NAT.Forwards); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
}

// A page that changed must produce an error, never empty or zero data.
func TestChangedPagesFail(t *testing.T) {
	blank := map[string]string{}
	files, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		blank[strings.TrimSuffix(f.Name(), ".html")] = "<html></html>"
	}
	r, ctx := saved(t, blank), t.Context()
	errs := map[string]error{}
	_, errs["status"] = r.System.Status.Get(ctx)
	_, errs["lan"] = r.Network.LAN.Get(ctx)
	_, errs["wan"] = r.Network.WAN.List(ctx)
	_, errs["clients"] = r.Network.Clients.List(ctx)
	_, errs["leases"] = r.Network.Leases.List(ctx)
	_, errs["traffic"] = r.Network.Traffic.List(ctx)
	_, errs["radios"] = r.WiFi.Radios.List(ctx)
	_, errs["networks"] = r.WiFi.Networks.List(ctx)
	_, errs["stations"] = r.WiFi.Stations.List(ctx)
	_, errs["forwards"] = r.NAT.Forwards.List(ctx)
	for name, err := range errs {
		if err == nil {
			t.Errorf("%s: no error for an unrecognised page", name)
		}
	}
}

// fakeRouter imitates the login protocol and records every request.
type fakeRouter struct {
	*httptest.Server
	requests []string
	expired  bool
}

func newFakeRouter(t *testing.T, password string) *fakeRouter {
	f := &fakeRouter{}
	login := fixture(t, "login.html")
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests = append(f.requests, r.Method+" "+r.URL.Path)
		if !strings.HasPrefix(r.Referer(), f.URL) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		ck, _ := r.Cookie(sessionCookie)
		switch {
		case r.URL.Path == "/" && r.Method == http.MethodPost:
			if r.FormValue("syspasswd") != fmt.Sprintf("%x", md5.Sum([]byte(password+":4044247a"))) {
				fmt.Fprint(w, `window.parent.location.href="/cgi-bin/logIn_mhs_pw_error.cgi";`)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "abc", Path: "/"})
		case r.URL.Path == "/":
			fmt.Fprint(w, login)
		case ck == nil || f.expired:
			http.Redirect(w, r, "/cgi-bin/logIn_mhs.cgi", http.StatusFound)
		case r.URL.Path == logoutPath:
		default:
			fmt.Fprint(w, fixture(t, strings.TrimPrefix(r.URL.Path, "/cgi-bin/")+".html"))
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func TestSession(t *testing.T) {
	f := newFakeRouter(t, "s3cret")
	id, err := Driver{}.Detect(t.Context(), f.URL)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, id, router.Identity{Driver: "mitrastar", Vendor: "MitraStar", Model: "GPT-2742GX4X5 v6", Tested: true})

	r, err := Driver{}.Open(t.Context(), f.URL, router.Credentials{Password: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	get(t, r.System.Status)
	get(t, r.Network.LAN)
	list(t, r.Network.WAN)
	list(t, r.Network.Clients)
	list(t, r.Network.Leases)
	list(t, r.Network.Traffic)
	list(t, r.WiFi.Radios)
	list(t, r.WiFi.Stations)
	list(t, r.NAT.Forwards)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	posts := 0
	for _, req := range f.requests {
		if !strings.HasPrefix(req, "GET ") {
			posts++
		}
	}
	if posts != 1 {
		t.Errorf("got %d non-GET requests, want only the login: %v", posts, f.requests)
	}
	if last := f.requests[len(f.requests)-1]; last != "GET "+logoutPath {
		t.Errorf("last request was %s, want logout", last)
	}
}

func TestWrongPasswordTriesOnce(t *testing.T) {
	f := newFakeRouter(t, "s3cret")
	_, err := Driver{}.Open(t.Context(), f.URL, router.Credentials{Password: "wrong"})
	if !errors.Is(err, router.ErrBadPassword) {
		t.Errorf("got %v, want ErrBadPassword", err)
	}
	equal(t, f.requests, []string{"GET /", "POST /"})
}

func TestExpiredSession(t *testing.T) {
	f := newFakeRouter(t, "s3cret")
	r, err := Driver{}.Open(t.Context(), f.URL, router.Credentials{Password: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	f.expired = true
	if _, err := r.Network.WAN.List(t.Context()); !errors.Is(err, errExpired) {
		t.Errorf("got %v, want errExpired", err)
	}
	if err := r.Close(); err != nil {
		t.Errorf("closing an expired session: %v", err)
	}
}

func TestDetectOtherRouter(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"other page": func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<title>LuCI</title>") },
		"redirect":   func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", http.StatusFound) },
		"forbidden":  func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
	} {
		s := httptest.NewServer(h)
		_, _, err := router.Detect(t.Context(), []router.Driver{Driver{}}, s.URL)
		s.Close()
		if !errors.Is(err, router.ErrNotDetected) {
			t.Errorf("%s: got %v, want ErrNotDetected", name, err)
		}
	}
}
