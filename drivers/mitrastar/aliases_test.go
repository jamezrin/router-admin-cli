package mitrastar

import (
	"net/netip"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func aliases(r *router.Router) router.Lister[router.LANAlias] { return r.Network.LANAliases }

func alias(s string, enabled bool) *router.LANAlias {
	return &router.LANAlias{Address: netip.MustParsePrefix(s), Enabled: enabled}
}

type aliasEdit = router.Edit[router.LANAlias]

func TestAliasLifeCycle(t *testing.T) {
	f := newFakeRouter(t)
	ed := aliases(open(t, f)).(router.Editor[router.LANAlias])
	equal(t, list(t, ed), []router.LANAlias(nil))
	form := func(on, address, mask string) string {
		return "LAN_IP_Alias_Enable_H=" + on + "&aliasFlag=Yes&lan_Alias_VC=0&uiViewAliasIPAddr=" + address + "&uiViewAliasNetMask=" + mask
	}
	for i, step := range []struct {
		after *router.LANAlias
		form  string
	}{
		{alias("192.168.2.1/24", true), form("Yes", "192.168.2.1", "255.255.255.0")},
		{alias("10.0.0.1/16", true), form("Yes", "10.0.0.1", "255.255.0.0")},
		{alias("10.0.0.1/16", false), form("No", "10.0.0.1", "255.255.0.0")},
		{nil, form("No", "", "")},
	} {
		e := aliasEdit{After: step.after}
		if now := list(t, ed); len(now) > 0 {
			e.Before = &now[0]
		}
		if err := router.Save(t.Context(), ed, e); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		equal(t, f.lan[aliasPage].posted[i].Encode(), step.form)
	}
	if err := ed.Check(t.Context(), aliasEdit{}); err == nil {
		t.Error("took an empty edit")
	}
}

func TestAliasEditor(t *testing.T) {
	t.Parallel()
	refuse := func(s, want string) drivertest.Refusal[router.LANAlias] {
		return drivertest.Refusal[router.LANAlias]{Edit: aliasEdit{After: alias(s, true)}, Want: want}
	}
	drivertest.RunEditor(t, suite, aliases, drivertest.Edits[router.LANAlias]{
		Valid: map[string]aliasEdit{"add": {After: alias("192.168.2.1/24", true)}, "add disabled": {After: alias("192.168.2.1/24", false)}},
		Stale: aliasEdit{Before: alias("192.168.3.1/24", true)},
		Refused: map[string]drivertest.Refusal[router.LANAlias]{
			"same network":   refuse("192.168.1.2/24", "main network"),
			"around it":      refuse("192.168.0.1/16", "main network"),
			"network itself": refuse("192.168.2.0/24", "not the address of a device"),
			"ipv6":           refuse("2001:db8::1/64", "IPv4"),
			"too small":      refuse("192.168.2.1/31", "IPv4"),
			"multicast":      refuse("224.0.0.1/24", "not the address of a device"),
		},
	})
}

func TestSecondAliasAndUsedAlias(t *testing.T) {
	f := newFakeRouter(t)
	page := f.lan[aliasPage]
	page.set(map[string]string{"LAN_IP_Alias_Enable": "Yes", "uiViewAliasIPAddr": "192.168.2.1", "uiViewAliasNetMask": "255.255.255.0"})
	ed := aliases(open(t, f)).(router.Editor[router.LANAlias])
	if err := ed.Check(t.Context(), aliasEdit{After: alias("192.168.3.1/24", true)}); err == nil {
		t.Error("added a second alias")
	}
	now := list(t, ed)[0]
	impact, err := ed.(aliasEditor).Impact(t.Context(), aliasEdit{Before: &now})
	if err != nil || !impact.Lockout {
		t.Errorf("got %+v, %v for removing an alias that may be in use", impact, err)
	}
	// The DHCP range would be left in no network.
	page.set(map[string]string{"StartIp": "192.168.2.33"})
	if err := ed.Check(t.Context(), aliasEdit{Before: &now}); err == nil {
		t.Error("removed the network of the DHCP range")
	}
}
