package mitrastar

import (
	"errors"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

var (
	ddnsOff = router.DynamicDNS{IPv6: true, Provider: "www.dyndns.org", Interface: "Internet"}
	ddnsOn  = router.DynamicDNS{Enabled: true, Provider: "www.no-ip.com", Interface: "VoIP_interface", Hostname: "home.example",
		Username: "user@example", Password: router.NewSecret("p&ss (1)")}
)

func ddnsOf(r *router.Router) router.Reader[router.DynamicDNS] { return r.Network.DDNS }

func ddnsSettingOf(t *testing.T, f *fakeWAN) router.Setting[router.DynamicDNS] {
	t.Helper()
	s, err := router.Changeable(ddnsOf(openWAN(t, f)))
	if !errors.Is(err, router.ErrUntested) {
		t.Fatalf("got %v, want ErrUntested", err)
	}
	return s
}

func TestDDNS(t *testing.T) {
	f := newFakeWAN(t)
	s := ddnsSettingOf(t, f)
	equal(t, get(t, s), ddnsOff)
	if err := router.SaveSetting(t.Context(), s, router.Edit[router.DynamicDNS]{Before: &ddnsOff, After: &ddnsOn}); err != nil {
		t.Error(err)
	}
	wantForm(t, f, ddnsPage, map[string]string{
		"SaveBtn": "SAVE", "Enable_DyDNS": "Yes", "allowIPv6": "No", "Enable_IA": "", "SERVICE_provider": "www.no-ip.com",
		"sysDNSHost": "home.example", "sysDNSUser": "user@example", "sysDNSPassword": "p&ss (1)", "sysDNSInterface": "nas1",
	})
	limits, err := s.(router.Limiter).Limits(t.Context())
	if err != nil {
		t.Error(err)
	}
	equal(t, limits, router.DynamicDNSLimits{
		Providers:  []string{"www.dyndns.org", "www.zoneedit.com", "www.no-ip.com"},
		Interfaces: []string{"Internet", "VoIP_interface", "IPTV_interface"},
	})
}

func TestDDNSStatus(t *testing.T) {
	f := newFakeWAN(t)
	r := openWAN(t, f)
	equal(t, get(t, r.Network.DDNSStatus), router.DynamicDNSStatus{})
	for id, text := range map[string]string{"ResultID": "Success", "TimeID": "2026-01-02 03:04:05", "IPID": "203.0.113.1", "IPv6ID": "2001:db8::1"} {
		i := strings.Index(f.pages[ddnsPage], `document.getElementById("`+id)
		j := strings.LastIndex(f.pages[ddnsPage][:i], "''")
		f.pages[ddnsPage] = f.pages[ddnsPage][:j+1] + text + f.pages[ddnsPage][j+1:]
	}
	equal(t, get(t, r.Network.DDNSStatus), router.DynamicDNSStatus{
		Result: "Success", UpdatedAt: "2026-01-02 03:04:05", IPv4: ip("203.0.113.1"), IPv6: ip("2001:db8::1"),
	})
}

func TestDDNSHiddenPassword(t *testing.T) {
	f := newFakeWAN(t)
	f.set(ddnsPage, map[string]string{"DDNSRadio": "1", "sysDNSHost": "home.example", "sysDNSUser": "me", "sysDNSPassword": "****"})
	s := ddnsSettingOf(t, f)
	b := get(t, s)
	a := b
	a.Hostname = "other.example"
	if err := s.Apply(t.Context(), router.Edit[router.DynamicDNS]{Before: &b, After: &a}); err == nil || len(f.forms) != 0 {
		t.Errorf("got %v after %d writes, want a request for the password", err, len(f.forms))
	}
}

func TestDDNSSetting(t *testing.T) {
	change := func(c func(*router.DynamicDNS)) router.Edit[router.DynamicDNS] {
		a := modified(ddnsOn, c)
		return router.Edit[router.DynamicDNS]{Before: &ddnsOff, After: &a}
	}
	refuse := func(want string, c func(*router.DynamicDNS)) drivertest.Refusal[router.DynamicDNS] {
		return drivertest.Refusal[router.DynamicDNS]{Edit: change(c), Want: want}
	}
	drivertest.RunSetting(t, suite, ddnsOf, drivertest.Edits[router.DynamicDNS]{
		Valid: map[string]router.Edit[router.DynamicDNS]{
			"enable":   change(func(*router.DynamicDNS) {}),
			"stay off": change(func(d *router.DynamicDNS) { *d = ddnsOff; d.Hostname = "home.example" }),
		},
		Stale: router.Edit[router.DynamicDNS]{Before: &ddnsOn, After: &ddnsOff},
		Refused: map[string]drivertest.Refusal[router.DynamicDNS]{
			"no host":       refuse("needs a host name", func(d *router.DynamicDNS) { d.Hostname = "" }),
			"no password":   refuse("needs a host name", func(d *router.DynamicDNS) { d.Password = router.Secret{} }),
			"provider":      refuse("one of: www.dyndns.org", func(d *router.DynamicDNS) { d.Provider = "x" }),
			"interface":     refuse("one of: Internet", func(d *router.DynamicDNS) { d.Interface = "x" }),
			"bad host":      refuse("cannot have spaces", func(d *router.DynamicDNS) { d.Hostname = "a;b" }),
			"long user":     refuse("up to 31", func(d *router.DynamicDNS) { d.Username = strings.Repeat("a", 32) }),
			"odd password":  refuse("accents", func(d *router.DynamicDNS) { d.Password = router.NewSecret("contraseña") }),
			"bad user also": refuse("cannot have spaces", func(d *router.DynamicDNS) { d.Username = "a b" }),
		},
	})
}
