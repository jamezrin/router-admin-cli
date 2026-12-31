package mitrastar

import (
	"net/url"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

var (
	phoneClass = router.QoSClass{ID: "1", Name: "phone", Enabled: true, Queue: "voice",
		Match: router.QoSMatch{EtherType: router.EtherIPv4, Protocol: "udp", DestinationPort: "5060-5061", Source: "!192.168.1.0/24"},
		Mark:  router.QoSMark{DSCP: "46"}}
	tvClass = router.QoSClass{ID: "2", Name: "tv", Queue: "bulk",
		Match: router.QoSMatch{Interface: "LAN2"},
		Mark:  router.QoSMark{Tag: router.TagAdd, VLAN: "2", Priority: "4"}}
	webClass = router.QoSClass{Name: "web", Enabled: true, Queue: "bulk",
		Match: router.QoSMatch{Interface: "WLAN", EtherType: router.EtherIPv6, Protocol: "tcp", DestinationPort: "443", TCPACK: "!yes",
			Destination: "2001:db8:7::/48", SourceMAC: "02:00:00:00:00:aa", DSCP: "0-10", Length: "100"}}
)

type classEdit = router.Edit[router.QoSClass]

func pickClasses(r *router.Router) router.Lister[router.QoSClass] { return r.QoS.Classes }

func TestQoSClasses(t *testing.T) {
	first, last := 0, 1
	id := func(c router.QoSClass, id string) router.QoSClass { c.ID = id; return c }
	r, f := openDialogs(t)
	equal(t, list(t, r.QoS.Classes), []router.QoSClass{phoneClass, tvClass})
	ed := r.QoS.Classes.(router.Editor[router.QoSClass])
	for _, tc := range []struct {
		name string
		edit classEdit
		want []router.QoSClass
	}{
		{"add first", classEdit{After: &webClass, At: &first}, []router.QoSClass{id(webClass, "3"), phoneClass, tvClass}},
		{"move", classEdit{Before: &tvClass, After: &tvClass, At: &last}, []router.QoSClass{id(webClass, "3"), tvClass, phoneClass}},
		{"remove", classEdit{Before: &tvClass}, []router.QoSClass{id(webClass, "2"), phoneClass}},
		{"add last", classEdit{After: &tvClass}, []router.QoSClass{id(webClass, "2"), phoneClass, id(tvClass, "3")}},
	} {
		if err := router.Save(t.Context(), ed, tc.edit); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		equal(t, list(t, ed), tc.want)
	}
	if len(f.forms) != 4 {
		t.Errorf("wrote %d times", len(f.forms))
	}
}

// The form has every field of the dialog's script, whatever the class uses.
func TestQoSClassForms(t *testing.T) {
	const web = "saveflag=add&index=3&active=1&className=web&classOrder=3&ToQueueSel=2&vlanTagAction=-1&vlanMark=&EthPriMark=-1&dscpAction=-1&dscpMark=" +
		"&FromInterfaceActiveCheck=1&FromInterfaceSel=AllWLAN&EtherTypeActiveCheck=1&EtherSel=2" +
		"&SrcMacActiveCheck=1&SrcMACTxt=02:00:00:00:00:aa&SrcMACMaskTxt=&SrcMACExcludeCheck=0" +
		"&DestMacActiveCheck=0&DestMACTxt=&DestMACMaskTxt=&DestMACExcludeCheck=0" +
		"&SrcIPActiveCheck=0&SrcIPTxt=&SrcIPMaskTxt=&SrcIPExcludeCheck=0&DestIPActiveCheck=0&DestIPTxt=&DestIPMaskTxt=&DestIPExcludeCheck=0" +
		"&SrcIPv6ActiveCheck=0&SrcIPv6Txt=&SrcIPv6MaskTxt=&SrcIPv6ExcludeCheck=0&DestIPv6ActiveCheck=1&DestIPv6Txt=2001:db8:7::&DestIPv6MaskTxt=48&DestIPv6ExcludeCheck=0" +
		"&SrcPortActiveCheck=0&SrcPortTxt=&SrcPortRangeTxt=&SrcPortExcludeCheck=0&DestPortActiveCheck=1&DestPortTxt=443&DestPortRangeTxt=&DestPortExcludeCheck=0" +
		"&EthPriActiveCheck=0&EthPriSel=0&EthPriExcludeCheck=0&VLANIDActiveCheck=0&VLANIDTxt=0&VLANIDExcludeCheck=0" +
		"&IPProtoActiveCheck=1&ProtoSel=6&UserDefinedProtoTxt=&ProtoExcludeCheck=0&IPLengthActiveCheck=1&IPLengthMinTxt=100&IPLengthMaxTxt=&IpLengthExcludeCheck=0" +
		"&DSCPActiveCheck=1&DSCPTxt=0&DSCPRangeTxt=10&DSCPExcludeCheck=0&TCPACKActiveCheck=1&TCPACKExcludeCheck=1"
	// A stored value that is not in use is kept.
	const tv = "saveflag=edit&index=2&active=1&className=tv&classOrder=2&ToQueueSel=2&vlanTagAction=1&vlanMark=2&EthPriMark=4&dscpAction=-1&dscpMark=" +
		"&FromInterfaceActiveCheck=1&FromInterfaceSel=InternetGatewayDevice.LANDevice.1.LANEthernetInterfaceConfig.2&EtherTypeActiveCheck=0&EtherSel=0" +
		"&SrcMacActiveCheck=0&SrcMACTxt=02:00:00:00:00:99&SrcMACMaskTxt=&SrcMACExcludeCheck=0" +
		"&DestMacActiveCheck=0&DestMACTxt=&DestMACMaskTxt=&DestMACExcludeCheck=0" +
		"&SrcIPActiveCheck=0&SrcIPTxt=&SrcIPMaskTxt=&SrcIPExcludeCheck=0&DestIPActiveCheck=0&DestIPTxt=&DestIPMaskTxt=&DestIPExcludeCheck=0" +
		"&SrcIPv6ActiveCheck=0&SrcIPv6Txt=&SrcIPv6MaskTxt=&SrcIPv6ExcludeCheck=0&DestIPv6ActiveCheck=0&DestIPv6Txt=&DestIPv6MaskTxt=&DestIPv6ExcludeCheck=0" +
		"&SrcPortActiveCheck=0&SrcPortTxt=&SrcPortRangeTxt=&SrcPortExcludeCheck=0&DestPortActiveCheck=0&DestPortTxt=&DestPortRangeTxt=&DestPortExcludeCheck=0" +
		"&EthPriActiveCheck=0&EthPriSel=0&EthPriExcludeCheck=0&VLANIDActiveCheck=0&VLANIDTxt=0&VLANIDExcludeCheck=0" +
		"&IPProtoActiveCheck=0&ProtoSel=&UserDefinedProtoTxt=&ProtoExcludeCheck=0&IPLengthActiveCheck=0&IPLengthMinTxt=&IPLengthMaxTxt=&IpLengthExcludeCheck=0" +
		"&DSCPActiveCheck=0&DSCPTxt=&DSCPRangeTxt=&DSCPExcludeCheck=0&TCPACKActiveCheck=0&TCPACKExcludeCheck=0"
	for form, e := range map[string]classEdit{
		web:                        {After: &webClass},
		tv:                         {Before: &tvClass, After: edited(tvClass, func(c *router.QoSClass) { c.Enabled = true })},
		"saveflag=delete&delidx=1": {Before: &phoneClass},
	} {
		r, f := openDialogs(t)
		if err := router.Save(t.Context(), r.QoS.Classes.(router.Editor[router.QoSClass]), e); err != nil {
			t.Fatal(err)
		}
		want, _ := url.ParseQuery(form)
		got, _ := url.ParseQuery(f.forms[0])
		equal(t, got, want)
	}
}

func TestQoSClassCriteriaAreReadBack(t *testing.T) {
	for name, change := range map[string]func(*router.QoSClass){
		"vlan": func(c *router.QoSClass) {
			c.Match = router.QoSMatch{EtherType: router.EtherVLAN, VLAN: "!6", Priority: "0"}
			c.Mark = router.QoSMark{Tag: router.TagRemark, VLAN: "7"}
		},
		"arp":      func(c *router.QoSClass) { c.Match = router.QoSMatch{EtherType: router.EtherARP} },
		"no match": func(c *router.QoSClass) { c.Match, c.Mark.Tag = router.QoSMatch{}, router.TagRemove },
		"protocol": func(c *router.QoSClass) {
			c.Match = router.QoSMatch{EtherType: router.EtherPPPoESession, Protocol: "47", Destination: "198.51.100.1"}
			c.Mark.DSCP = "0"
		},
		"masked MAC": func(c *router.QoSClass) {
			c.Match = router.QoSMatch{DestinationMAC: "!02:00:00:00:00:00/ff:ff:ff:00:00:00"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, _ := openDialogs(t)
			if err := router.Save(t.Context(), r.QoS.Classes.(router.Editor[router.QoSClass]), classEdit{After: edited(webClass, change)}); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestQoSClassEditor(t *testing.T) {
	add := func(change func(*router.QoSClass)) classEdit { return classEdit{After: edited(webClass, change)} }
	far := 5
	drivertest.RunEditor(t, suite, pickClasses, drivertest.Edits[router.QoSClass]{
		Valid: map[string]classEdit{"add": {After: &webClass}, "remove": {Before: &phoneClass}},
		Stale: classEdit{Before: edited(phoneClass, func(c *router.QoSClass) { c.Enabled = false })},
		Refused: map[string]drivertest.Refusal[router.QoSClass]{
			"name":              refusal(add(func(c *router.QoSClass) { c.Name = "" }), "the name must"),
			"used name":         refusal(add(func(c *router.QoSClass) { c.Name = "tv" }), "already a class"),
			"no queue":          refusal(add(func(c *router.QoSClass) { c.Queue = "" }), "choose the queue: voice, bulk"),
			"position":          refusal(classEdit{After: &webClass, At: &far}, "position"),
			"interface":         refusal(add(func(c *router.QoSClass) { c.Match.Interface = "LAN9" }), "no interface"),
			"port without TCP":  refusal(add(func(c *router.QoSClass) { c.Match.Protocol, c.Match.TCPACK = "47", "" }), "needs the protocol"),
			"ACK of UDP":        refusal(add(func(c *router.QoSClass) { c.Match.Protocol = "udp" }), "the TCP ACK needs"),
			"address and ether": refusal(add(func(c *router.QoSClass) { c.Match.Destination = "10.0.0.0/8" }), "not of the protocol"),
			"address alone":     refusal(add(func(c *router.QoSClass) { c.Match = router.QoSMatch{Source: "10.0.0.0/8"} }), "needs the ether type"),
			"VLAN":              refusal(add(func(c *router.QoSClass) { c.Match.VLAN = "6" }), "802.1q"),
			"DSCP mark":         refusal(add(func(c *router.QoSClass) { c.Match, c.Mark.DSCP = router.QoSMatch{}, "5" }), "a new DSCP needs"),
			"not normalized":    refusal(add(func(c *router.QoSClass) { c.Match.Protocol = "6" }), "not normalized"),
		},
	})
}

func TestQoSClassPositionsMustBeClear(t *testing.T) {
	r, f := openDialogs(t)
	f.lists["classes"].rows[1].Set("classOrder", "1")
	if got, err := r.QoS.Classes.List(t.Context()); err == nil {
		t.Errorf("got %v for two classes in one position", got)
	}
}
