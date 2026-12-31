package mitrastar

import (
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func pick[F any](name string) func(*router.Router) F { return drivertest.Extension[F](name) }

func TestConditionalPools(t *testing.T) {
	t.Parallel()
	first := conditionalPool{
		ID: "1", Enabled: true, Start: ip("192.168.1.200"), End: ip("192.168.1.210"), Gateway: ip("192.168.1.1"), Netmask: ip("255.255.255.0"),
		DNS1: ip("203.0.113.26"), VendorID: "VENDORA", Match: "substring", Option240Enabled: true, Option240: ":::::239.0.2.1:22222",
	}
	second := conditionalPool{
		ID: "2", Enabled: true, Start: ip("192.168.1.211"), End: ip("192.168.1.220"), Gateway: ip("192.168.1.1"), Netmask: ip("255.255.255.0"),
		VendorID: "VENDORB", Match: "substring",
	}
	pools := pick[router.Lister[conditionalPool]]("conditional-pools")
	equal(t, list(t, pools(saved(t, nil))), []conditionalPool{first, second})

	edit := func(p conditionalPool, change func(*conditionalPool)) router.Edit[conditionalPool] {
		return router.Edit[conditionalPool]{Before: &p, After: editTo(p, change)}
	}
	refuse := func(p conditionalPool, change func(*conditionalPool), want string) drivertest.Refusal[conditionalPool] {
		return drivertest.Refusal[conditionalPool]{Edit: edit(p, change), Want: want}
	}
	valid := map[string]router.Edit[conditionalPool]{
		"range": edit(first, func(p *conditionalPool) { p.Start = ip("192.168.1.205") }),
		"options": edit(second, func(p *conditionalPool) {
			p.Match, p.Exclude, p.Option77Enabled, p.Option77 = "exact", true, true, "tv"
		}),
	}
	off := edit(second, func(p *conditionalPool) { p.Enabled = false })
	posted := map[string]map[string]string{
		"range": {"conserStart": "192.168.1.205"},
		"options": {"conser2Otp60Type": "Exact", "conser2VendorIdEx": "1", "dhcpOption77Active_2": "Yes",
			"conser2Otp77": "dHY="},
	}
	for name, e := range valid {
		f := newFakeRouter(t)
		if err := router.Save(t.Context(), pools(open(t, f)).(router.Editor[conditionalPool]), e); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		wantPosted(t, f.lan[lanSetupPage], untouchedLAN, posted[name])
	}
	valid["off"] = off
	drivertest.RunEditor(t, suite, pools, drivertest.Edits[conditionalPool]{
		Valid: valid,
		Stale: edit(*editTo(first, func(p *conditionalPool) { p.VendorID = "OLD" }), func(p *conditionalPool) { p.Enabled = false }),
		Refused: map[string]drivertest.Refusal[conditionalPool]{
			"add":            {Edit: router.Edit[conditionalPool]{After: &first}, Want: "two conditional pools"},
			"remove":         {Edit: router.Edit[conditionalPool]{Before: &first}, Want: "two conditional pools"},
			"id":             refuse(first, func(p *conditionalPool) { p.ID = "2" }, "id"),
			"main range":     refuse(first, func(p *conditionalPool) { p.Start = ip("192.168.1.100") }, "overlaps the DHCP range"),
			"other pool":     refuse(first, func(p *conditionalPool) { p.End = ip("192.168.1.215") }, "overlap"),
			"same vendor":    refuse(first, func(p *conditionalPool) { p.VendorID = "VENDORB" }, "same vendor id"),
			"no vendor":      refuse(first, func(p *conditionalPool) { p.VendorID = "" }, "needs a vendor id"),
			"match":          refuse(first, func(p *conditionalPool) { p.Match = "regexp" }, "compared by"),
			"gateway":        refuse(first, func(p *conditionalPool) { p.Gateway = ip("192.168.9.1") }, "network of its gateway"),
			"dns followed":   refuse(second, func(p *conditionalPool) { p.DNS1 = ip("192.0.2.1") }, "of the LAN"),
			"strange option": refuse(first, func(p *conditionalPool) { p.Option240 = "a\nb" }, "plain characters"),
		},
	})
}

// A pool that is off is sent blank, as the page does.
func TestDisableConditionalPool(t *testing.T) {
	f := newFakeRouter(t)
	ed := pick[router.Lister[conditionalPool]]("conditional-pools")(open(t, f)).(router.Editor[conditionalPool])
	before := list(t, ed)[1]
	if err := ed.Apply(t.Context(), router.Edit[conditionalPool]{Before: &before, After: editTo(before, func(p *conditionalPool) { p.Enabled = false })}); err != nil {
		t.Fatal(err)
	}
	form := f.lan[lanSetupPage]
	for _, name := range []string{"dhcpOption77Active_2", "conser2Otp77"} {
		if form.posted[0].Has(name) {
			t.Errorf("sent %s", name)
		}
	}
	for name, want := range map[string]string{"dhcpConSer2Active": "No", "conser2Start": "0.0.0.0", "conser2Otp60": "0", "dhcpConSerActive": "Yes"} {
		if got := form.posted[0].Get(name); got != want {
			t.Errorf("%s: sent %q, want %q", name, got, want)
		}
	}
}
