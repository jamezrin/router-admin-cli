package cli

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// orderedList is an editable list of anything, with an order.
type orderedList[T router.Item[T]] struct{ items []T }

func (f *orderedList[T]) Ordered() {}

func (f *orderedList[T]) List(context.Context) ([]T, error) { return slices.Clone(f.items), nil }

func (f *orderedList[T]) Check(context.Context, router.Edit[T]) error { return nil }

func (f *orderedList[T]) Apply(_ context.Context, e router.Edit[T]) error {
	at := len(f.items)
	if e.Before != nil {
		at = slices.Index(f.items, *e.Before)
		f.items = slices.Delete(f.items, at, at+1)
	}
	if e.At != nil {
		at = *e.At
	}
	if e.After != nil {
		f.items = slices.Insert(f.items, at, *e.After)
	}
	return nil
}

type fakeValue[T any] struct{ value T }

func (f *fakeValue[T]) Get(context.Context) (T, error) { return f.value, nil }

func (f *fakeValue[T]) Check(context.Context, router.Edit[T]) error { return nil }

func (f *fakeValue[T]) Apply(_ context.Context, e router.Edit[T]) error {
	f.value = *e.After
	return nil
}

// checkCommands runs each command on a new list and compares what is left.
func checkCommands[T router.Item[T]](t *testing.T, items []T, set func(*router.Router, router.Lister[T]), cases map[string][]T) {
	t.Helper()
	for command, want := range cases {
		t.Run(command, func(t *testing.T) {
			f := &orderedList[T]{items: slices.Clone(items)}
			d := &fakeDriver{extend: func(r *router.Router) { set(r, f) }}
			out, err := runOn(t, d, strings.Fields(command)...)
			if want == nil {
				if err == nil {
					t.Errorf("no error: %s", out)
				}
				want = items
			} else if err != nil {
				t.Error(err)
			}
			if !slices.Equal(f.items, want) {
				t.Errorf("got  %+v\nwant %+v\n%s", f.items, want, out)
			}
		})
	}
}

func TestStaticRouteCommands(t *testing.T) {
	vpn := router.StaticRoute{ID: "1", Destination: netip.MustParsePrefix("10.8.0.0/16"), Gateway: netip.MustParseAddr("192.168.1.40"), Interface: "LAN", Metric: 2}
	host := router.StaticRoute{Destination: netip.MustParsePrefix("198.51.100.7/32"), Interface: "Internet"}
	direct, far := vpn, vpn
	direct.Gateway = netip.Addr{}
	far.Destination, far.Metric = netip.MustParsePrefix("10.0.0.0/8"), 0
	checkCommands(t, []router.StaticRoute{vpn}, func(r *router.Router, l router.Lister[router.StaticRoute]) { r.Network.StaticRoutes = l },
		map[string][]router.StaticRoute{
			"routes static": {vpn},
			"routes add 198.51.100.7 --dev Internet -y":      {vpn, host},
			"routes edit 10.8.0.0/16 --via none -y":          {direct},
			"routes edit 1 --to 10.0.0.0/8 --metric 0 -y":    {far},
			"routes rm 10.8.0.0/16 -y":                       {},
			"routes rm 10.8.0.0/16 -y --dry-run":             {vpn},
			"routes add nowhere -y":                          nil,
			"routes add 10.9.0.0/16 --via 192.168.1.1/24 -y": nil,
			"routes edit 1 -y":                               nil,
			"routes edit 1 --to 10.0.0.0/99 -y":              nil,
		})
}

func TestQoSItemCommands(t *testing.T) {
	voice := router.QoSQueue{ID: "1", Name: "voice", Enabled: true, Interface: "WAN", Priority: 7}
	off, slow := voice, voice
	off.Enabled = false
	slow.RateKbps = 100
	checkCommands(t, []router.QoSQueue{voice}, func(r *router.Router, l router.Lister[router.QoSQueue]) { r.QoS.Queues = l },
		map[string][]router.QoSQueue{
			"qos queues": {voice},
			"qos queues add --name bulk --priority 1 --disabled -y": {voice, {Name: "bulk", Interface: "WAN", Priority: 1}},
			"qos queues edit voice --rate 100 -y":                   {slow},
			"qos queues disable voice -y":                           {off},
			"qos queues rm 1 -y":                                    {},
			"qos queues add --name bulk -y":                         nil,
		})
	guests := router.QoSShaper{ID: "1", Interface: "WLAN6", RateKbps: 2000, Enabled: true}
	faster := guests
	faster.RateKbps = 9000
	checkCommands(t, []router.QoSShaper{guests}, func(r *router.Router, l router.Lister[router.QoSShaper]) { r.QoS.Shapers = l },
		map[string][]router.QoSShaper{
			"qos shapers": {guests},
			"qos shapers add --interface LAN1 --rate 5 -y": {guests, {Interface: "LAN1", RateKbps: 5, Enabled: true}},
			"qos shapers edit WLAN6 --rate 9000 -y":        {faster},
			"qos shapers add --rate 5 -y":                  nil,
		})
}

func TestQoSClassCommands(t *testing.T) {
	calls := router.QoSClass{ID: "1", Name: "calls", Queue: "voice", Enabled: true, Match: router.QoSMatch{EtherType: "ipv4", Protocol: "udp", DestinationPort: "5060"}}
	rest := router.QoSClass{ID: "2", Name: "rest", Queue: "bulk"}
	web := router.QoSClass{Name: "web", Queue: "bulk", Enabled: true, Match: router.QoSMatch{Protocol: "tcp", SourcePort: "!80-90"}, Mark: router.QoSMark{DSCP: "8"}}
	open := calls
	open.Match.DestinationPort = ""
	checkCommands(t, []router.QoSClass{calls, rest}, func(r *router.Router, l router.Lister[router.QoSClass]) { r.QoS.Classes = l },
		map[string][]router.QoSClass{
			"qos classes": {calls, rest},
			"qos classes add --name web --queue bulk --protocol 6 --source-port !80-90 --set-dscp 08 --position 2 -y": {calls, web, rest},
			"qos classes edit calls --dest-port= -y":                {open, rest},
			"qos classes move rest 1 -y":                            {rest, calls},
			"qos classes move calls 1 -y":                           {calls, rest},
			"qos classes rm calls -y":                               {rest},
			"qos classes move calls first -y":                       nil,
			"qos classes move calls 3 -y":                           nil,
			"qos classes add --name x --queue bulk --dscp 64 -y":    nil,
			"qos classes add --name x --queue bulk --position 0 -y": nil,
		})
}

func TestQoSClassTable(t *testing.T) {
	d := &fakeDriver{extend: func(r *router.Router) {
		r.QoS.Classes = &orderedList[router.QoSClass]{items: []router.QoSClass{
			{ID: "7", Name: "calls", Queue: "voice", Match: router.QoSMatch{Protocol: "udp", DSCP: "!1"}, Mark: router.QoSMark{Tag: "remove"}}, {ID: "3", Name: "rest"},
		}}
	}}
	out, err := runOn(t, d, "qos", "classes")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"protocol udp dscp !1", "tag remove", "all traffic"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}

func TestQoSSettingCommands(t *testing.T) {
	for command, want := range map[string]router.QoSSettings{
		"qos":                      {Enabled: true, UpstreamKbps: 5},
		"qos off -y":               {UpstreamKbps: 5},
		"qos upstream auto -y":     {Enabled: true},
		"qos upstream 90 -y":       {Enabled: true, UpstreamKbps: 90},
		"qos upstream 9 --dry-run": {Enabled: true, UpstreamKbps: 5},
	} {
		s := &fakeValue[router.QoSSettings]{router.QoSSettings{Enabled: true, UpstreamKbps: 5}}
		if out, err := runOn(t, &fakeDriver{extend: func(r *router.Router) { r.QoS.Settings = s }}, strings.Fields(command)...); err != nil || s.value != want {
			t.Errorf("%s: got %+v, %v\n%s", command, s.value, err, out)
		}
	}
	s := &fakeValue[router.QoSScheduler]{router.QoSScheduler{Mode: router.StrictPriority}}
	if _, err := runOn(t, &fakeDriver{extend: func(r *router.Router) { r.QoS.Scheduler = s }}, "qos", "scheduler", "weighted", "-y"); err != nil || s.value.Mode != router.WeightedRoundRobin {
		t.Errorf("got %+v, %v", s.value, err)
	}
}
