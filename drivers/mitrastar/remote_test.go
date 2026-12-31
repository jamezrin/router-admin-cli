package mitrastar

import (
	"net/url"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

var (
	httpService  = router.RemoteService{Name: "http", LAN: true, Port: 80}
	httpsService = router.RemoteService{Name: "https", LAN: true, Port: 443}
	sshService   = router.RemoteService{Name: "ssh", LAN: true, Port: 22}
	snmpService  = router.RemoteService{Name: "snmp", Port: 161}
	dnsService   = router.RemoteService{Name: "dns", LAN: true, Port: 53}
	pingService  = router.RemoteService{Name: "ping", LAN: true, WAN: true}
)

type remoteEdit = router.Edit[router.RemoteService]

func trusted(t testing.TB, s string) router.AddrRanges {
	t.Helper()
	l, err := router.ParseAddrRanges(s)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// changed returns an edit of a service.
func changed(s router.RemoteService, change func(*router.RemoteService)) remoteEdit {
	after := s
	change(&after)
	return remoteEdit{Before: &s, After: &after}
}

func pickRemote(r *router.Router) router.Lister[router.RemoteService] { return r.System.Remote }

func TestRemote(t *testing.T) {
	r := saved(t, nil)
	equal(t, list(t, r.System.Remote), []router.RemoteService{httpService, httpsService, sshService, snmpService, dnsService, pingService})
	equal(t, get(t, r.System.RemoteSwitch), router.RemoteSwitch{})

	ssh := fixture(t, "RemMagSSH.cgi.html")
	ranged := strings.NewReplacer(`value="all" checked`, `value="all"`, `value="range"`, `value="range" checked`).Replace(ssh)
	with := func(from, to string) string {
		return strings.NewReplacer(`"txtsship3" value="0.0.0.0"`, `"txtsship3" value="`+from+`"`, `"txtsship4" value="0.0.0.0"`, `"txtsship4" value="`+to+`"`).Replace(ranged)
	}
	for name, tc := range map[string]struct{ page, want string }{
		"range":        {with("192.168.1.10", "192.168.1.20"), "192.168.1.10-192.168.1.20"},
		"one address":  {with("192.168.1.10", "0.0.0.0"), "192.168.1.10"},
		"no addresses": {ranged, ""},
		"bad address":  {with("192.168.1.10", "x"), ""},
		"new access":   {strings.ReplaceAll(ssh, `"LAN"`, `"Anywhere"`), ""},
		"bad port":     {strings.ReplaceAll(ssh, `"22"`, `"ssh"`), ""},
		"no access":    {strings.ReplaceAll(ssh, "selected", ""), ""},
	} {
		got, err := saved(t, map[string]string{"RemMagSSH.cgi": tc.page}).System.Remote.List(t.Context())
		if tc.want == "" {
			if err == nil {
				t.Errorf("%s: got %v, want an error", name, got)
			}
			continue
		}
		if err != nil || got[2].Trusted.String() != tc.want {
			t.Errorf("%s: got %v, %v, want %s", name, got, err, tc.want)
		}
	}
}

func remoteEdits(t testing.TB) map[string]remoteEdit {
	return map[string]remoteEdit{
		"ssh port and ranges": changed(sshService, func(s *router.RemoteService) {
			s.Port = 2222
			s.Trusted = trusted(t, "192.168.1.10,2001:db8::1-2001:db8::9")
		}),
		"https only": changed(httpsService, func(s *router.RemoteService) { s.WAN = true }),
		"snmp":       changed(snmpService, func(s *router.RemoteService) { s.LAN = true }),
		"dns":        changed(dnsService, func(s *router.RemoteService) { s.LAN = false }),
		"ping":       changed(pingService, func(s *router.RemoteService) { s.LAN, s.WAN = false, true }),
	}
}

func TestRemoteEditor(t *testing.T) {
	t.Parallel()
	refuse := func(s router.RemoteService, change func(*router.RemoteService), want string) drivertest.Refusal[router.RemoteService] {
		return drivertest.Refusal[router.RemoteService]{Edit: changed(s, change), Want: want}
	}
	drivertest.RunEditor(t, suite, pickRemote, drivertest.Edits[router.RemoteService]{
		Valid: remoteEdits(t),
		Stale: remoteEdit{Before: &router.RemoteService{Name: "ssh", WAN: true, Port: 22}, After: &sshService},
		Refused: map[string]drivertest.Refusal[router.RemoteService]{
			"empty":         {Edit: remoteEdit{}, Want: "empty edit"},
			"add":           {Edit: remoteEdit{After: &sshService}, Want: "cannot be added"},
			"remove":        {Edit: remoteEdit{Before: &sshService}, Want: "cannot be removed"},
			"rename":        refuse(sshService, func(s *router.RemoteService) { s.Name = "telnet" }, "renamed"),
			"dns to WAN":    refuse(dnsService, func(s *router.RemoteService) { s.WAN = true }, "does not offer"),
			"dns port":      refuse(dnsService, func(s *router.RemoteService) { s.Port = 54 }, "cannot be changed"),
			"ping port":     refuse(pingService, func(s *router.RemoteService) { s.Port = 1 }, "cannot be changed"),
			"port 0":        refuse(sshService, func(s *router.RemoteService) { s.Port = 0 }, "1 to 65535"),
			"CWMP port":     refuse(sshService, func(s *router.RemoteService) { s.Port = 7547 }, "something else"),
			"used port":     refuse(httpService, func(s *router.RemoteService) { s.Port = 443 }, "used by https"),
			"many ranges":   refuse(sshService, func(s *router.RemoteService) { s.Trusted = trusted(t, "10.0.0.1,10.0.0.2,10.0.0.3,10.0.0.4,10.0.0.5") }, "up to 4"),
			"not a device":  refuse(sshService, func(s *router.RemoteService) { s.Trusted = trusted(t, "192.168.1.0-192.168.1.9") }, "addresses of devices"),
			"loopback only": refuse(sshService, func(s *router.RemoteService) { s.Trusted = trusted(t, "127.0.0.1") }, "addresses of devices"),
		},
	})
}

// saveForm saves an edit and returns the form that it posted.
func saveForm(t *testing.T, save func(*router.Router) error) url.Values {
	t.Helper()
	f := newFakeRouter(t)
	if err := save(open(t, f)); err != nil {
		t.Fatal(err)
	}
	if len(f.forms.posted) != 1 {
		t.Fatalf("wrote %d times, want 1", len(f.forms.posted))
	}
	return f.forms.posted[0]
}

func saveRemote(t *testing.T, e remoteEdit) url.Values {
	t.Helper()
	return saveForm(t, func(r *router.Router) error {
		return router.Save(t.Context(), r.System.Remote.(router.Editor[router.RemoteService]), e)
	})
}

// fields builds a form from "name=value" pairs.
func fields(t *testing.T, s string) url.Values {
	t.Helper()
	v, err := url.ParseQuery(strings.Join(strings.Fields(s), "&"))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

const commonRemoteForm = ` Activate_H=Yes CommonActivateRDO=Yes CommonDisActivateRDO=No `

// The router gets every field that the page's script sends.
func TestRemoteForms(t *testing.T) {
	edits := remoteEdits(t)
	equal(t, saveRemote(t, edits["ssh port and ranges"]), fields(t, commonRemoteForm+`RemMagSSH_H=1 PageNum=7 Application_H=SSH
		SSHAccessInterface=LAN SSHservicePort=2222 btnssh1=range radioFlag=0 txtsship1=192.168.1.10 txtsship2=192.168.1.10
		txtsship3=2001:db8::1 txtsship4=2001:db8::9 txtsship5=0.0.0.0 txtsship6=0.0.0.0 txtsship7=0.0.0.0 txtsship8=0.0.0.0`))
	equal(t, saveRemote(t, edits["https only"]), fields(t, commonRemoteForm+`RemMagWWW_H=1 PageNum=1 Application_H=Web Activate_H2=Yes
		Application_H2=HTTPS is_chile_flag=0
		WWWAccessInterface=LAN serverWebPort=80 btnwww=all radioFlag=1 serverWebClientIP1=0.0.0.0 serverWebClientIP2=0.0.0.0
		serverWebClientIP3=0.0.0.0 serverWebClientIP4=0.0.0.0 serverWebClientIP5=0.0.0.0 serverWebClientIP6=0.0.0.0
		serverWebClientIP7=0.0.0.0 serverWebClientIP8=0.0.0.0
		HttpsAccessInterface=Both serverHttpsPort=443 btnHttps=all radioFlag2=1 serverHttpsClientIP1=0.0.0.0 serverHttpsClientIP2=0.0.0.0
		serverHttpsClientIP3=0.0.0.0 serverHttpsClientIP4=0.0.0.0 serverHttpsClientIP5=0.0.0.0 serverHttpsClientIP6=0.0.0.0
		serverHttpsClientIP7=0.0.0.0 serverHttpsClientIP8=0.0.0.0`))
	equal(t, saveRemote(t, edits["dns"]), fields(t, commonRemoteForm+`RemMagDNS_H=1 PageNum=5 Application_H=DNS DNSAccessInterface=Disable
		DNSservicePort=53 btndns1=all radioFlag=1 txtdnsip1=0.0.0.0 txtdnsip2=0.0.0.0 txtdnsip3=0.0.0.0 txtdnsip4=0.0.0.0
		txtdnsip5=0.0.0.0 txtdnsip6=0.0.0.0 txtdnsip7=0.0.0.0 txtdnsip8=0.0.0.0`))
	equal(t, saveRemote(t, edits["ping"]), fields(t, commonRemoteForm+`RemMagICMP_H=1 PageNum=6 Application_H=Ping MISCAccessInterface=WAN
		btnicmp1=all radioFlag=1 txticmpip1=0.0.0.0 txticmpip2=0.0.0.0 txticmpip3=0.0.0.0 txticmpip4=0.0.0.0
		txticmpip5=0.0.0.0 txticmpip6=0.0.0.0 txticmpip7=0.0.0.0 txticmpip8=0.0.0.0`))
	// SNMP shares its page with the extension, whose fields stay as they were.
	equal(t, saveRemote(t, edits["snmp"]), fields(t, snmpForm+`SNMPAccessInterface=LAN`))
}

func TestRemoteImpact(t *testing.T) {
	r := saved(t, nil)
	for name, tc := range map[string]struct {
		edit      remoteEdit
		lockout   bool
		reconnect bool
		warning   string // empty means none
	}{
		"close http":       {changed(httpService, func(s *router.RemoteService) { s.LAN = false }), true, true, "cannot use the web panel by http"},
		"move https":       {changed(httpsService, func(s *router.RemoteService) { s.Port = 8443 }), true, true, "port 8443"},
		"trust few":        {changed(httpService, func(s *router.RemoteService) { s.Trusted = trusted(t, "192.168.1.10") }), true, true, "this computer has one"},
		"open https":       {changed(httpsService, func(s *router.RemoteService) { s.WAN = true }), false, true, "opens https of the router to the whole Internet"},
		"open ssh":         {changed(sshService, func(s *router.RemoteService) { s.WAN = true }), false, false, "opens ssh of the router to the whole Internet"},
		"open ssh to some": {changed(sshService, func(s *router.RemoteService) { s.WAN = true; s.Trusted = trusted(t, "203.0.113.9") }), false, false, "to 203.0.113.9 on the Internet"},
		"close ping":       {changed(pingService, func(s *router.RemoteService) { s.WAN = false }), false, false, ""},
		"snmp":             {changed(snmpService, func(s *router.RemoteService) { s.LAN = true }), false, true, ""},
	} {
		c, err := router.Plan(t.Context(), r.System.Remote.(router.Editor[router.RemoteService]), tc.edit)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		i := c.Impact
		if i.Lockout != tc.lockout || (i.Reconnect != nil) != tc.reconnect || !strings.Contains(i.Warning, tc.warning) || (tc.warning == "") != (i.Warning == "") {
			t.Errorf("%s: got %+v", name, i)
		}
	}
}

func TestRemoteSwitch(t *testing.T) {
	t.Parallel()
	off, on := router.RemoteSwitch{}, router.RemoteSwitch{Enabled: true}
	turnOn := router.Edit[router.RemoteSwitch]{Before: &off, After: &on}
	pick := func(r *router.Router) router.Reader[router.RemoteSwitch] { return r.System.RemoteSwitch }
	drivertest.RunSetting(t, suite, pick, drivertest.Edits[router.RemoteSwitch]{
		Valid:   map[string]router.Edit[router.RemoteSwitch]{"turn on": turnOn},
		Stale:   router.Edit[router.RemoteSwitch]{Before: &on, After: &off},
		Refused: map[string]drivertest.Refusal[router.RemoteSwitch]{"empty": {Want: "empty edit"}},
	})
	form := saveForm(t, func(r *router.Router) error {
		return router.SaveSetting(t.Context(), pick(r).(router.Setting[router.RemoteSwitch]), turnOn)
	})
	equal(t, form, fields(t, `RemoteGeneralFlag=1 RemoteActiveRadioFlag=Yes`))

	c, err := router.PlanSetting(t.Context(), pick(saved(t, nil)).(router.Setting[router.RemoteSwitch]), turnOn)
	if err != nil || !strings.HasSuffix(c.Impact.Warning, ": ping") {
		t.Errorf("got %+v, %v, want a warning about ping", c.Impact, err)
	}
}
