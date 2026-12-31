package mitrastar

import (
	"context"
	"regexp"
	"slices"
	"testing"

	"github.com/jamezrin/router-admin-cli/internal/anonymize"
	"github.com/jamezrin/router-admin-cli/router"
)

func TestPagesAreSafeToRead(t *testing.T) {
	unsafe := regexp.MustCompile(`(?i)reboot|delete|ip_up_down|register|connectionStatus_p1|JSON|\.asp|logout|sessionkey`)
	for _, name := range pageNames {
		if unsafe.MatchString(name) {
			t.Errorf("%s has side effects", name)
		}
	}
	if len(slices.Compact(slices.Sorted(slices.Values(pageNames)))) != len(pageNames) {
		t.Error("repeated pages")
	}
}

func TestReadPage(t *testing.T) {
	var got string
	r := newRouter(device{fetch: func(_ context.Context, path string) (string, error) {
		got = path
		return "page", nil
	}}, nil)
	if s, err := r.Pages.Read(t.Context(), "nat.cgi"); s != "page" || err != nil || got != "/cgi-bin/nat.cgi" {
		t.Errorf("got %q, %v from %s", s, err, got)
	}
}

// Recorded pages are only useful if a driver can read them.
func TestAnonymisedPagesStillParse(t *testing.T) {
	names := []string{"applications.cgi", "broadband.cgi", "connection_table_list.cgi", "deviceinfo.cgi", "lan_v4.cgi", "statusview.cgi",
		"sysinfo.cgi", "traffic_lan_frame.cgi", "traffic_wan_frame2.cgi", "wlan5_moreAP.cgi", "wlan5_staionInfo_list.cgi",
		"wlan5_staionInfo_list1.cgi", "wlan_moreAP.cgi", "wlan_staionInfo_list.cgi", "staticDHCP.cgi", "dhcp_static_list.cgi"}
	raw := map[string]string{}
	for _, name := range names {
		if !slices.Contains(pageNames, name) {
			t.Errorf("%s is read by the driver but not recorded", name)
		}
		raw[name] = fixture(t, name+".html")
	}
	clean, withheld := anonymize.New().Pages(raw)
	if len(withheld) > 0 {
		t.Fatalf("withheld %v", withheld)
	}
	before, after := saved(t, nil), saved(t, clean)

	s, want := get(t, after.System.Status), get(t, before.System.Status)
	if s.Serial == want.Serial || s.MAC == "" {
		t.Errorf("serial %s, MAC %s", s.Serial, s.MAC)
	}
	s.Serial, s.MAC, s.Firmware = want.Serial, want.MAC, want.Firmware
	equal(t, s, want)
	get(t, after.Network.LAN)
	sameLength(t, "WAN connections", before.Network.WAN, after.Network.WAN)
	sameLength(t, "clients", before.Network.Clients, after.Network.Clients)
	sameLength(t, "leases", before.Network.Leases, after.Network.Leases)
	sameLength(t, "interfaces", before.Network.Traffic, after.Network.Traffic)
	sameLength(t, "radios", before.WiFi.Radios, after.WiFi.Radios)
	sameLength(t, "networks", before.WiFi.Networks, after.WiFi.Networks)
	sameLength(t, "stations", before.WiFi.Stations, after.WiFi.Stations)
	sameLength(t, "rules", before.NAT.Forwards, after.NAT.Forwards)
}

func sameLength[T any](t *testing.T, what string, before, after router.Lister[T]) {
	t.Helper()
	if b, a := len(list(t, before)), len(list(t, after)); a != b {
		t.Errorf("%d %s, want %d", a, what, b)
	}
}
