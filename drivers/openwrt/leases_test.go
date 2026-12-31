package openwrt

import (
	"maps"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

var (
	nas = router.StaticLease{ID: "cfg053837", Name: "nas", MAC: "02:00:00:00:00:50", IP: ip("192.168.1.50"), Enabled: true}
	// This one has two addresses, and printer has no IP.
	laptop   = router.StaticLease{ID: "laptop", MAC: "02:00:00:00:00:60 02:00:00:00:00:61", IP: ip("192.168.1.60")}
	printer  = router.StaticLease{ID: "cfg073837", Name: "printer", MAC: "02:00:00:00:00:70", Enabled: true}
	newLease = router.StaticLease{MAC: "02:00:00:00:00:99", IP: ip("192.168.1.99"), Enabled: true}
)

func pickLeases(r *router.Router) router.Lister[router.StaticLease] { return r.Network.Leases }

func TestLeases(t *testing.T) {
	r := open(t, newFakeRouter(t))
	equal(t, list(t, r.Network.Leases), []router.StaticLease{nas, laptop, printer})
	if r.Network.StaticDHCP != nil {
		t.Error("OpenWrt always honours static leases")
	}
}

func TestEditLeases(t *testing.T) {
	type lease = router.StaticLease
	refuse := func(e router.Edit[lease], want string) drivertest.Refusal[lease] {
		return drivertest.Refusal[lease]{Edit: e, Want: want}
	}
	add := func(f func(*lease)) router.Edit[lease] {
		e := edited(newLease, f)
		e.Before = nil
		return e
	}
	gone := nas
	gone.IP = ip("192.168.1.99")
	drivertest.RunEditor(t, suite, pickLeases, drivertest.Edits[lease]{
		Valid: map[string]router.Edit[lease]{
			"add":                  {After: &newLease},
			"add turned off":       add(func(l *lease) { l.Enabled = false }),
			"remove":               {Before: &nas},
			"change":               edited(nas, func(l *lease) { l.Name, l.MAC, l.IP = "disk", newLease.MAC, newLease.IP }),
			"enable with two MACs": edited(laptop, func(l *lease) { l.Enabled = true }),
			"address, two MACs":    edited(laptop, func(l *lease) { l.IP = ip("192.168.1.61") }),
			"address, had none":    edited(printer, func(l *lease) { l.IP = ip("192.168.1.61") }),
			"disable without IP":   edited(printer, func(l *lease) { l.Enabled = false }),
		},
		Stale: router.Edit[lease]{Before: &gone},
		Refused: map[string]drivertest.Refusal[lease]{
			"nothing":        refuse(router.Edit[lease]{}, "empty edit"),
			"one MAC of two": refuse(edited(laptop, func(l *lease) { l.MAC = newLease.MAC }), "single MAC"),
			"new DUID":       refuse(edited(nas, func(l *lease) { l.DUID = "00" }), "DUID"),
			"bad MAC":        refuse(add(func(l *lease) { l.MAC = "x" }), "not the MAC address"),
			"multicast MAC":  refuse(add(func(l *lease) { l.MAC = "01:00:5e:00:00:01" }), "not the MAC address"),
			"bad name":       refuse(add(func(l *lease) { l.Name = "a b" }), "host name"),
			"other network":  refuse(add(func(l *lease) { l.IP = ip("10.0.0.1") }), "not in a local network"),
			"router":         refuse(add(func(l *lease) { l.IP = ip("192.168.1.1") }), "the router itself"),
			"used IP":        refuse(add(func(l *lease) { l.IP = nas.IP }), "already reserved"),
			"used MAC":       refuse(add(func(l *lease) { l.MAC = nas.MAC }), "already has a lease"),
		},
	})
}

func TestLeaseOptionsSurvive(t *testing.T) {
	f := newFakeRouter(t)
	want := maps.Clone(f.section("dhcp", "nas"))
	want["mac"] = []any{newLease.MAC} // still a list
	ed, _ := router.Editable(open(t, f).Network.Leases)
	if err := router.Save(t.Context(), ed, edited(nas, func(l *router.StaticLease) { l.MAC = newLease.MAC })); err != nil {
		t.Fatal(err)
	}
	equal(t, f.section("dhcp", "nas"), want)
	if want["leasetime"] != "infinite" {
		t.Error("the fixture has no option to preserve")
	}
}

// Leases may identify a device by more than one MAC address. What cannot be
// changed is kept.
func TestUnusualLeases(t *testing.T) {
	for name, c := range map[string]struct {
		set     map[string]any // in the section of nas, where nil deletes
		want    router.StaticLease
		mac, ip string // errors when changing them, if any
	}{
		"DUID and MAC": {set: map[string]any{"duid": "0001AB"}, mac: "single MAC",
			want: router.StaticLease{MAC: nas.MAC, DUID: "0001ab", IP: nas.IP}},
		"only DUIDs": {set: map[string]any{"mac": nil, "duid": []any{"0001ab", "0002cd"}}, mac: "single MAC",
			want: router.StaticLease{DUID: "0001ab 0002cd", IP: nas.IP}},
		"only a name": {set: map[string]any{"mac": nil}, mac: "single MAC", want: router.StaticLease{IP: nas.IP}},
		"ignored":     {set: map[string]any{"ip": "ignore"}, ip: "ignore the device", want: router.StaticLease{MAC: nas.MAC}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRouter(t)
			s := f.section("dhcp", "nas")
			for k, v := range c.set {
				if v == nil {
					delete(s, k)
				} else {
					s[k] = v
				}
			}
			r := open(t, f)
			c.want.ID, c.want.Name, c.want.Enabled = nas.ID, nas.Name, true
			equal(t, list(t, r.Network.Leases)[0], c.want)
			ed, _ := router.Editable(r.Network.Leases)
			try := func(what, refusal string, change func(*router.StaticLease)) {
				err := ed.Check(t.Context(), edited(c.want, change))
				if refusal == "" && err != nil || refusal != "" && (err == nil || !strings.Contains(err.Error(), refusal)) {
					t.Errorf("%s: got %v, want %q", what, err, refusal)
				}
			}
			try("MAC", c.mac, func(l *router.StaticLease) { l.MAC = newLease.MAC })
			try("IP", c.ip, func(l *router.StaticLease) { l.IP = newLease.IP })

			want := maps.Clone(s)
			want["enable"] = "0"
			if err := router.Save(t.Context(), ed, edited(c.want, func(l *router.StaticLease) { l.Enabled = false })); err != nil {
				t.Fatal(err)
			}
			equal(t, f.section("dhcp", "nas"), want)
		})
	}
}
