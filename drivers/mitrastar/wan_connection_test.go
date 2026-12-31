package mitrastar

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

var (
	internet = router.WANConnection{
		ID: "1,1,1,1", Name: "Internet", Enabled: true, Encapsulation: "PPPoE", VLAN: 6, Priority: 1, MTU: 1492, MRU: 1492,
		IPVersion: router.DualStack, NAT: router.NATOn, DefaultRoute4: true, DefaultRoute6: true,
		DNS1: ip("203.0.113.6"), DNS2: ip("203.0.113.7"), Username: "user@example", Password: router.NewSecret("made-up"),
	}
	phone = router.WANConnection{
		ID: "0,1,1,1", Name: "VoIP_interface", Enabled: true, Encapsulation: "IPoE", VLAN: 3, Priority: 4, MTU: 1500,
		IPVersion: router.IPv4Only, NAT: router.NATOn,
	}
	tv = router.WANConnection{
		ID: "0,1,1,2", Name: "IPTV_interface", Enabled: true, Encapsulation: "IPoE", VLAN: 2, Priority: 4, MTU: 1500,
		IPVersion: router.IPv4Only, NAT: router.NATOn, Address: netip.MustParsePrefix("203.0.113.3/19"), Gateway: ip("203.0.113.4"),
		DNS1: ip("203.0.113.8"), DNS2: ip("203.0.113.9"),
	}
)

// What the panel sends if nothing is changed, worked out from its script.
var internetForm = map[string]string{
	"TypeValue": "GPON", "TransModeValue": "GPON", "wanType": "1", "wanIA": "1,1,1", "RN_WANGPONformSaveFlag": "1",
	"RN_ModeFlag": "0", "wanTypeRadio": "2", "RN_EncapFlag": "1", "RN_IPbtn": "DHCP", "ipv6Flag": "1", "RN_DNSbtn": "UserDefined",
	"RN_IPAddr": "203.0.113.1", "RN_Subnet": "255.255.255.255", "RN_Gateway": "203.0.113.5",
	"RN_PrimaryDns": "203.0.113.6", "RN_SecondaryDns": "203.0.113.7", "option77TypeRadio": "0", "option77value": "",
	"Ipv6DyStRadio": "0", "wan_IPv6Addr": "::", "wan_IPv6Prefix": "0", "wan_IPv6DefGw": "::", "wan_IPv6DNS1": "::", "wan_IPv6DNS2": "::",
	"PPPIPv6PDRadio": "1", "DynIPv6EnableRadio": "SLAAC", "PPPIPv6ModeRadio": "SLAAC", "ipVerRadio": "1", "RN_IPv6Default_WAN_H": "1",
	"RN_UserName": "user@example", "RN_Password": "made-up", "RN_ServiceName": "", "wan_PPPGetIP": "Dynamic", "RN_ConnNail": "AlwaysOn",
	"RN_TimeOut": "0", "RN_PPPAuth": "AUTO", "VLANEnableFlag": "1", "Wan_Priority": "1", "Wan_VID": "6", "RN_Active_H": "1",
	"RN_Default_WAN_H": "1", "RN_Name": "Internet", "wan_ENCAP": "PPPoE", "RADVDEnable": "",
	"wan_QOS": "ubr", "wan_PCR": "0", "wan_SCR": "0", "wan_MBS": "0", "RN_AdvformSaveFlag": "2", "wanTypeFlag": "No",
	"RN_QoS": "ubr", "RN_PeakRate": "", "RN_SustainRate": "", "RN_BurstSize": "", "RN_RIPDirection": "IN Only", "RN_RIPVersion": "RIPv2",
	"RN_Multicast": "No", "RN_MVLAN": "0", "RN_MLDproxy": "No", "RN_MTU": "1492", "RN_MRU": "1492", "DHCP_VendorClass": "",
	"Proxy_version": "", "WAN_PPP_PASS": "No", "NATTypeSetIndex": "0", "FullSetIndex": "0", "RN_SelNAT": "Enable",
}

var phoneForm = overlay(internetForm, map[string]string{
	"wanType": "0", "wanTypeRadio": "0", "RN_EncapFlag": "0", "ipv6Flag": "0", "RN_DNSbtn": "FromISP",
	"RN_IPAddr": "203.0.113.2", "RN_Subnet": "255.255.224.0", "RN_Gateway": "203.0.113.4", "RN_PrimaryDns": "0.0.0.0", "RN_SecondaryDns": "0.0.0.0",
	"PPPIPv6PDRadio": "0", "ipVerRadio": "0", "RN_IPv6Default_WAN_H": "", "RN_UserName": "", "RN_Password": "",
	"wan_PPPGetIP": "", "RN_ConnNail": "OnDemand", "RN_TimeOut": "", "Wan_Priority": "4", "Wan_VID": "3", "RN_Default_WAN_H": "",
	"RN_Name": "VoIP_interface", "wan_ENCAP": "IPoE", "RN_MTU": "1500", "RN_MRU": "",
})

var tvForm = overlay(phoneForm, map[string]string{
	"wanIA": "1,1,2", "wanTypeRadio": "1", "RN_IPbtn": "Static", "RN_DNSbtn": "UserDefined", "RN_IPAddr": "203.0.113.3",
	"RN_PrimaryDns": "203.0.113.8", "RN_SecondaryDns": "203.0.113.9", "Wan_VID": "2", "RN_Name": "IPTV_interface",
})

type wanEdit = router.Edit[router.WANConnection]

func editedWAN(c router.WANConnection, change func(*router.WANConnection)) wanEdit {
	after := c
	change(&after)
	return wanEdit{Before: &c, After: &after}
}

func wanEditorOf(t *testing.T, f *fakeWAN) router.Editor[router.WANConnection] {
	t.Helper()
	ed, err := router.Editable(openWAN(t, f).Network.WANConnections)
	if !errors.Is(err, router.ErrUntested) {
		t.Fatalf("got %v, want ErrUntested", err)
	}
	return ed
}

func TestWANConnections(t *testing.T) {
	equal(t, list(t, openWAN(t, newFakeWAN(t)).Network.WANConnections), []router.WANConnection{internet, phone, tv})
}

func TestWANConnectionsReadOddPages(t *testing.T) {
	f := newFakeWAN(t)
	f.set(internetDialog, map[string]string{"RN_Password": "", "RN_IP": "0", "RN_Mode": "0"})
	f.setVar(internetDialog, "wan_mtu", "N/A")
	f.set(phoneDialog, map[string]string{"RN_Mode": "1", "Enable_VLAN": ""})
	got := list(t, openWAN(t, f).Network.WANConnections)
	if got[0].Password != router.HiddenSecret() || got[0].MTU != 1492 || got[0].Address.String() != "203.0.113.1/32" {
		t.Errorf("got %+v", got[0])
	}
	if !got[1].Bridged || got[1].VLAN != 0 || got[1].Encapsulation != "Bridge" {
		t.Errorf("got %+v", got[1])
	}
}

func TestWANFields(t *testing.T) {
	for _, field := range []string{"RN_Name", "RN_SelNATMode", "ipVerRadio", "Wan_VID", "RN_EncapMode_R"} {
		f := newFakeWAN(t)
		f.pages[internetDialog] = strings.ReplaceAll(f.pages[internetDialog], `"`+field+`"`, `"renamed"`)
		if _, err := openWAN(t, f).Network.WANConnections.List(t.Context()); err == nil {
			t.Errorf("no error without %s", field)
		}
	}
}

func TestWANForms(t *testing.T) {
	for name, tc := range map[string]struct {
		edit  wanEdit
		setup func(*fakeWAN)
		base  map[string]string
		form  map[string]string // what differs from base
	}{
		"turn off phone": {edit: editedWAN(phone, func(c *router.WANConnection) { c.Enabled = false }), base: phoneForm,
			form: map[string]string{"RN_Active_H": "0"}},
		"turn off TV": {edit: editedWAN(tv, func(c *router.WANConnection) { c.Enabled = false }), base: tvForm,
			form: map[string]string{"RN_Active_H": "0"}},
		"packet sizes": {edit: editedWAN(internet, func(c *router.WANConnection) { c.MTU, c.MRU = 1480, 1400 }), base: internetForm,
			form: map[string]string{"RN_MTU": "1480", "RN_MRU": "1400", "RN_AdvformSaveFlag": "3"}},
		"VLAN": {edit: editedWAN(internet, func(c *router.WANConnection) { c.VLAN, c.Priority = 20, 0 }), base: internetForm,
			form: map[string]string{"Wan_VID": "20", "Wan_Priority": "0"}},
		"no VLAN": {edit: editedWAN(internet, func(c *router.WANConnection) { c.VLAN, c.Priority = 0, 0 }), base: internetForm,
			form: map[string]string{"VLANEnableFlag": "0"}},
		"operator's DNS": {edit: editedWAN(internet, func(c *router.WANConnection) { c.DNS1, c.DNS2 = netip.Addr{}, netip.Addr{} }), base: internetForm,
			form: map[string]string{"RN_DNSbtn": "FromISP"}},
		"own DNS": {edit: editedWAN(phone, func(c *router.WANConnection) { c.DNS1, c.DNS2 = ip("192.0.2.1"), ip("192.0.2.2") }), base: phoneForm,
			form: map[string]string{"RN_DNSbtn": "UserDefined", "RN_PrimaryDns": "192.0.2.1", "RN_SecondaryDns": "192.0.2.2"}},
		"IPv4 only": {edit: editedWAN(internet, func(c *router.WANConnection) { c.IPVersion = router.IPv4Only }), base: internetForm,
			form: map[string]string{"ipVerRadio": "0", "ipv6Flag": "0"}},
		"no NAT": {edit: editedWAN(phone, func(c *router.WANConnection) { c.NAT = router.NATOff }), base: phoneForm,
			form: map[string]string{"RN_SelNAT": "Disabled"}},
		"login": {edit: editedWAN(internet, func(c *router.WANConnection) { c.Username, c.Password = "me@example", router.NewSecret("n&w=1") }), base: internetForm,
			form: map[string]string{"RN_UserName": "me@example", "RN_Password": "n&w=1"}},
		"keeps odd settings": {
			edit: editedWAN(internet, func(c *router.WANConnection) { c.Enabled = false }),
			setup: func(f *fakeWAN) {
				f.set(internetDialog, map[string]string{"RN_Multicast": "IGMPv3", "RN_RIPDirection": "None", "WAN_PPP_PASS": "Yes", "RN_MVLAN": "9", "NATTypeSetIndex": "3"})
			},
			base: internetForm,
			form: map[string]string{"RN_Active_H": "0", "RN_Multicast": "Yes", "Proxy_version": "IGMPv3", "RN_RIPDirection": "None", "RN_RIPVersion": "N/A",
				"WAN_PPP_PASS": "Yes", "RN_MVLAN": "9", "NATTypeSetIndex": "3"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeWAN(t)
			if tc.setup != nil {
				tc.setup(f)
			}
			if err := router.Save(t.Context(), wanEditorOf(t, f), tc.edit); err != nil {
				t.Error(err)
			}
			wantForm(t, f, wanPage, overlay(tc.base, tc.form))
		})
	}
}

func TestWANHiddenPassword(t *testing.T) {
	f := newFakeWAN(t)
	f.set(internetDialog, map[string]string{"RN_Password": "********"})
	ed := wanEditorOf(t, f)
	b := list(t, ed)[0]
	if err := ed.Apply(t.Context(), editedWAN(b, func(c *router.WANConnection) { c.MTU = 1400 })); err == nil || len(f.forms) != 0 {
		t.Errorf("got %v after %d writes, want a request for the password", err, len(f.forms))
	}
	if err := ed.Apply(t.Context(), editedWAN(b, func(c *router.WANConnection) { c.MTU, c.Password = 1400, router.NewSecret("x") })); err != nil {
		t.Error(err)
	}
}

func TestWANImpact(t *testing.T) {
	i, err := wanEditor{}.Impact(t.Context(), editedWAN(internet, func(c *router.WANConnection) { c.Enabled = false }))
	if err != nil || !strings.Contains(i.Warning, "Internet") || i.Lockout || i.Reconnect != nil {
		t.Errorf("got %+v, %v: the LAN session survives", i, err)
	}
	if i, _ := (wanEditor{}).Impact(t.Context(), editedWAN(phone, func(c *router.WANConnection) { c.MTU = 1400 })); !strings.Contains(i.Warning, "phone") {
		t.Errorf("got %+v", i)
	}
}

func TestWANConnectionEditor(t *testing.T) {
	drivertest.RunEditor(t, suite, func(r *router.Router) router.Lister[router.WANConnection] { return r.Network.WANConnections },
		drivertest.Edits[router.WANConnection]{
			Valid: map[string]wanEdit{
				"disable": editedWAN(phone, func(c *router.WANConnection) { c.Enabled = false }),
				"VLAN":    editedWAN(internet, func(c *router.WANConnection) { c.VLAN = 100 }),
			},
			Stale: editedWAN(modified(internet, func(c *router.WANConnection) { c.VLAN = 7 }), func(c *router.WANConnection) { c.VLAN = 8 }),
			Refused: map[string]drivertest.Refusal[router.WANConnection]{
				"add":             {Edit: wanEdit{After: &phone}, Want: "cannot add"},
				"remove":          {Edit: wanEdit{Before: &phone}, Want: "cannot add"},
				"rename":          {Edit: editedWAN(phone, func(c *router.WANConnection) { c.Name = "x" }), Want: "can only change"},
				"user of IPoE":    {Edit: editedWAN(phone, func(c *router.WANConnection) { c.Username = "x" }), Want: "can only change"},
				"address":         {Edit: editedWAN(tv, func(c *router.WANConnection) { c.Gateway = ip("192.0.2.1") }), Want: "can only change"},
				"used VLAN":       {Edit: editedWAN(phone, func(c *router.WANConnection) { c.VLAN = 6 }), Want: "Internet already uses VLAN 6"},
				"VLAN too high":   {Edit: editedWAN(phone, func(c *router.WANConnection) { c.VLAN = 4095 }), Want: "1 to 4094"},
				"priority":        {Edit: editedWAN(phone, func(c *router.WANConnection) { c.Priority = 8 }), Want: "0 to 7"},
				"priority alone":  {Edit: editedWAN(phone, func(c *router.WANConnection) { c.VLAN = 0 }), Want: "needs a VLAN"},
				"MTU of PPPoE":    {Edit: editedWAN(internet, func(c *router.WANConnection) { c.MTU = 1500 }), Want: "128 to 1492"},
				"MRU":             {Edit: editedWAN(internet, func(c *router.WANConnection) { c.MRU = 100 }), Want: "128 to 1492"},
				"one DNS":         {Edit: editedWAN(internet, func(c *router.WANConnection) { c.DNS2 = netip.Addr{} }), Want: "two IPv4 DNS"},
				"static no DNS":   {Edit: editedWAN(tv, func(c *router.WANConnection) { c.DNS1, c.DNS2 = netip.Addr{}, netip.Addr{} }), Want: "two IPv4 DNS"},
				"IPv6 DNS":        {Edit: editedWAN(internet, func(c *router.WANConnection) { c.DNS2 = ip("2001:db8::1") }), Want: "two IPv4 DNS"},
				"full NAT":        {Edit: editedWAN(phone, func(c *router.WANConnection) { c.NAT = router.NATFull }), Want: "NAT cannot"},
				"IP version":      {Edit: editedWAN(phone, func(c *router.WANConnection) { c.IPVersion = "x" }), Want: "unknown IP version"},
				"user with space": {Edit: editedWAN(internet, func(c *router.WANConnection) { c.Username = "a b" }), Want: "without spaces"},
				"no password":     {Edit: editedWAN(internet, func(c *router.WANConnection) { c.Password = router.Secret{} }), Want: "without spaces"},
			},
		})
}
