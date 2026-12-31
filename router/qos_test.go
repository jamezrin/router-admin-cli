package router

import (
	"strings"
	"testing"
)

func TestNormalizeQoSClass(t *testing.T) {
	got, err := QoSClass{
		Match: QoSMatch{Protocol: "!6", SourcePort: "080-80", DestinationPort: "1-65535", Source: "192.168.1.9/24", Destination: "!2001:DB8::1/128",
			SourceMAC: "02-00-00-00-00-AA/FF-FF-FF-FF-FF-FF", DestinationMAC: "02:00:00:00:00:aa/ff:00:00:00:00:00", TCPACK: "!yes"},
		Mark: QoSMark{DSCP: "05", Tag: TagRemark, Priority: "0"},
	}.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	want := QoSClass{
		Match: QoSMatch{Protocol: "!tcp", SourcePort: "80", DestinationPort: "1-65535", Source: "192.168.1.0/24", Destination: "!2001:db8::1",
			SourceMAC: "02:00:00:00:00:aa", DestinationMAC: "02:00:00:00:00:aa/ff:00:00:00:00:00", TCPACK: "!yes"},
		Mark: QoSMark{DSCP: "5", Tag: TagRemark, Priority: "0"},
	}
	if got != want {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	for want, c := range map[string]QoSClass{
		"ether type":      {Match: QoSMatch{EtherType: "ipx"}},
		"source MAC":      {Match: QoSMatch{SourceMAC: "02:00"}},
		"source: ":        {Match: QoSMatch{Source: "!"}},
		"source port":     {Match: QoSMatch{SourcePort: "0"}},
		"valid range":     {Match: QoSMatch{DestinationPort: "90-80"}},
		"length":          {Match: QoSMatch{Length: "45"}},
		"DSCP":            {Match: QoSMatch{DSCP: "0-64"}},
		"protocol":        {Match: QoSMatch{Protocol: "256"}},
		"VLAN":            {Match: QoSMatch{VLAN: "1-2"}},
		"TCP ACK":         {Match: QoSMatch{TCPACK: "no"}},
		"new DSCP":        {Mark: QoSMark{DSCP: "64"}},
		"and a priority":  {Mark: QoSMark{Tag: TagAdd, VLAN: "6"}},
		"or a priority":   {Mark: QoSMark{Tag: TagRemark}},
		"to be added":     {Mark: QoSMark{VLAN: "6"}},
		"VLAN tag action": {Mark: QoSMark{Tag: "drop"}},
	} {
		if _, err := c.Normalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}
