package mitrastar

import (
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func TestQoSSettings(t *testing.T) {
	pick := func(r *router.Router) router.Reader[router.QoSSettings] { return r.QoS.Settings }
	auto, off := router.QoSSettings{Enabled: true}, router.QoSSettings{UpstreamKbps: 300000}
	drivertest.RunSetting(t, suite, pick, drivertest.Edits[router.QoSSettings]{
		Valid:   map[string]router.Edit[router.QoSSettings]{"off": {Before: &auto, After: &off}},
		Stale:   router.Edit[router.QoSSettings]{Before: &off, After: &auto},
		Refused: map[string]drivertest.Refusal[router.QoSSettings]{"negative": refusal(router.Edit[router.QoSSettings]{Before: &auto, After: &router.QoSSettings{UpstreamKbps: -1}}, "not a valid speed")},
	})
	r, f := openDialogs(t)
	s := r.QoS.Settings.(router.Setting[router.QoSSettings])
	for _, e := range []router.Edit[router.QoSSettings]{{Before: &auto, After: &off}, {Before: &off, After: &auto}} {
		if err := router.SaveSetting(t.Context(), s, e); err != nil {
			t.Fatal(err)
		}
	}
	equal(t, f.forms, []string{"QoS_Active=0&Submit=Apply&WebWanManagUpStreamRate=300000", "QoS_Active=1&Submit=Apply&WebWanManagUpStreamRate="})
	f.pages[qosPage] = strings.Replace(f.pages[qosPage], "kbps", "Mbps", 1)
	if got, err := s.Get(t.Context()); err == nil {
		t.Errorf("got %+v in an unknown unit", got)
	}
}

func TestQoSScheduler(t *testing.T) {
	pick := func(r *router.Router) router.Reader[router.QoSScheduler] { return r.QoS.Scheduler }
	strict, weighted := router.QoSScheduler{Mode: router.StrictPriority}, router.QoSScheduler{Mode: router.WeightedRoundRobin}
	drivertest.RunSetting(t, suite, pick, drivertest.Edits[router.QoSScheduler]{
		Valid:   map[string]router.Edit[router.QoSScheduler]{"weighted": {Before: &strict, After: &weighted}},
		Stale:   router.Edit[router.QoSScheduler]{Before: &weighted, After: &strict},
		Refused: map[string]drivertest.Refusal[router.QoSScheduler]{"unknown": refusal(router.Edit[router.QoSScheduler]{Before: &strict, After: &router.QoSScheduler{Mode: "fair"}}, "unknown scheduler")},
	})
	r, f := openDialogs(t)
	if err := router.SaveSetting(t.Context(), r.QoS.Scheduler.(router.Setting[router.QoSScheduler]), router.Edit[router.QoSScheduler]{Before: &strict, After: &weighted}); err != nil {
		t.Fatal(err)
	}
	equal(t, f.forms, []string{"saveflag=SchedulerChange&scheduler=WRR"})
}

func TestQoSQueues(t *testing.T) {
	pick := func(r *router.Router) router.Lister[router.QoSQueue] { return r.QoS.Queues }
	voice := router.QoSQueue{ID: "1", Name: "voice", Enabled: true, Interface: "WAN", Priority: 7, RateKbps: 512}
	bulk := router.QoSQueue{ID: "2", Name: "bulk", Interface: "WAN"}
	games := router.QoSQueue{Name: "games", Enabled: true, Interface: "WAN", Priority: 5}
	faster := *edited(bulk, func(q *router.QoSQueue) { q.Priority, q.RateKbps, q.Enabled = 1, 2000, true })
	checkForms(t, pick, map[string]formCase[router.QoSQueue]{
		"add": {router.Edit[router.QoSQueue]{After: &games}, []router.QoSQueue{voice, bulk, *edited(games, func(q *router.QoSQueue) { q.ID = "3" })},
			"saveflag=add&PriorityChange=1&WebQueueActiveCfg=Active&QueueObjectIndex=3&QueueNameTxt=games&WebQueueInterface=WAN&WebQueueOriginalPriority=-1&WebQueuePriority=5&WebQueueRate="},
		"replace": {router.Edit[router.QoSQueue]{Before: &bulk, After: &faster}, []router.QoSQueue{voice, faster},
			"saveflag=edit&PriorityChange=1&WebQueueActiveCfg=Active&QueueObjectIndex=2&QueueNameTxt=bulk&WebQueueInterface=WAN&WebQueueOriginalPriority=0&WebQueuePriority=1&WebQueueRate=2000"},
		"same priority": {router.Edit[router.QoSQueue]{Before: &voice, After: edited(voice, func(q *router.QoSQueue) { q.RateKbps = 0 })},
			[]router.QoSQueue{*edited(voice, func(q *router.QoSQueue) { q.RateKbps = 0 }), bulk},
			"saveflag=edit&PriorityChange=0&WebQueueActiveCfg=Active&QueueObjectIndex=1&QueueNameTxt=voice&WebQueueInterface=WAN&WebQueueOriginalPriority=7&WebQueuePriority=7&WebQueueRate="},
	})
	add := func(change func(*router.QoSQueue)) router.Edit[router.QoSQueue] {
		return router.Edit[router.QoSQueue]{After: edited(games, change)}
	}
	drivertest.RunEditor(t, suite, pick, drivertest.Edits[router.QoSQueue]{
		Valid: map[string]router.Edit[router.QoSQueue]{"add": {After: &games}},
		Stale: router.Edit[router.QoSQueue]{Before: &faster},
		Refused: map[string]drivertest.Refusal[router.QoSQueue]{
			"name":      refusal(add(func(q *router.QoSQueue) { q.Name = "my games" }), "letters, digits"),
			"used name": refusal(add(func(q *router.QoSQueue) { q.Name = "voice" }), "already a queue"),
			"interface": refusal(add(func(q *router.QoSQueue) { q.Interface = "LAN" }), "choose one of WAN"),
			"priority":  refusal(add(func(q *router.QoSQueue) { q.Priority = 8 }), `no priority "8"`),
			"rate":      refusal(add(func(q *router.QoSQueue) { q.RateKbps = -1 }), "not a valid speed"),
			"in use":    refusal(router.Edit[router.QoSQueue]{Before: &voice}, "in use by a class"),
			"order":     refusal(router.Edit[router.QoSQueue]{After: &games, At: new(int)}, "order"),
		},
	})
}

func TestUnusedQueueCanBeRemoved(t *testing.T) {
	r, f := openDialogs(t)
	f.lists["classes"].rows = f.lists["classes"].rows[:1]
	queues := list(t, r.QoS.Queues)
	if err := router.Save(t.Context(), r.QoS.Queues.(router.Editor[router.QoSQueue]), router.Edit[router.QoSQueue]{Before: &queues[1]}); err != nil {
		t.Fatal(err)
	}
	equal(t, f.forms, []string{"delidx=2&saveflag=delete"})
}

func TestUsedQueueStaysEnabled(t *testing.T) {
	r, f := openDialogs(t)
	f.lists["queues"].script["InUseQueue = false"] = "InUseQueue = true"
	q := list(t, r.QoS.Queues)[0]
	err := r.QoS.Queues.(router.Editor[router.QoSQueue]).Check(t.Context(), router.Edit[router.QoSQueue]{Before: &q, After: edited(q, func(q *router.QoSQueue) { q.Enabled = false })})
	if err == nil || !strings.Contains(err.Error(), "must be enabled") {
		t.Errorf("got %v", err)
	}
}

func TestQoSShapers(t *testing.T) {
	pick := func(r *router.Router) router.Lister[router.QoSShaper] { return r.QoS.Shapers }
	guests := router.QoSShaper{ID: "1", Interface: "WLAN6", RateKbps: 20000, Enabled: true}
	wired := router.QoSShaper{Interface: "LAN3", RateKbps: 5000}
	off := *edited(guests, func(s *router.QoSShaper) { s.Enabled = false })
	checkForms(t, pick, map[string]formCase[router.QoSShaper]{
		"add": {router.Edit[router.QoSShaper]{After: &wired}, []router.QoSShaper{guests, *edited(wired, func(s *router.QoSShaper) { s.ID = "2" })},
			"saveflag=add&WebShaperActiveCfg=&ShaperObjectIndex=2&WebShaperRate=5000&WebShaperInterface=InternetGatewayDevice.LANDevice.1.LANEthernetInterfaceConfig.3"},
		"disable": {router.Edit[router.QoSShaper]{Before: &guests, After: &off}, []router.QoSShaper{off},
			"saveflag=edit&WebShaperActiveCfg=&ShaperObjectIndex=1&WebShaperRate=20000&WebShaperInterface=InternetGatewayDevice.LANDevice.1.WLANConfiguration.6"},
		"remove": {router.Edit[router.QoSShaper]{Before: &guests}, nil, "saveflag=delete&delidx=1"},
	})
	drivertest.RunEditor(t, suite, pick, drivertest.Edits[router.QoSShaper]{
		Valid: map[string]router.Edit[router.QoSShaper]{"add": {After: &wired}, "remove": {Before: &guests}},
		Stale: router.Edit[router.QoSShaper]{Before: &off},
		Refused: map[string]drivertest.Refusal[router.QoSShaper]{
			"no limit":  refusal(router.Edit[router.QoSShaper]{After: &router.QoSShaper{Interface: "WAN"}}, "needs a speed"),
			"duplicate": refusal(router.Edit[router.QoSShaper]{After: &router.QoSShaper{Interface: "WLAN6", RateKbps: 1}}, "already has a shaper"),
			"interface": refusal(router.Edit[router.QoSShaper]{After: &router.QoSShaper{Interface: "WLAN2", RateKbps: 1}}, "Internet, VoIP_interface, IPTV_interface, LAN1"),
		},
	})
}

func TestWeightedQueues(t *testing.T) {
	blank := fixture(t, "queue_add.cgi.html")
	a, b := strings.Index(blank, `<select name="WebQueuePriority"`), strings.Index(blank, `<input name="WebQueueRate"`)
	dialog := blank[:a] + `<select name="WebQueueWeight" id="WebQueueWeight"><option value="1">1</option><option value="15" selected>15</option></select>` + blank[b:]
	p, err := parsePage("queue_add.cgi", dialog)
	if err != nil {
		t.Fatal(err)
	}
	if q := qosQueues.parse(p); q.Weight != 15 || q.Priority != 0 || p.err != nil {
		t.Errorf("got %+v, %v", q, p.err)
	}
	q := router.QoSQueue{Name: "games", Enabled: true, Interface: "WAN", Weight: 15}
	form, err := queueForm(dialogChange[router.QoSQueue]{after: q, dialog: p})
	if want := fields(t, "saveflag=add PriorityChange=0 WebQueueActiveCfg=Active QueueObjectIndex=1 QueueNameTxt=games WebQueueInterface=WAN WebQueueWeight=15 WebQueueRate="); err != nil || form.Encode() != want.Encode() {
		t.Errorf("got %v, %v", form, err)
	}
	strict, _ := parsePage("queue_add.cgi", blank)
	for want, tc := range map[string]struct {
		dialog *page
		change func(*router.QoSQueue)
	}{
		`no weight "16"`:    {p, func(q *router.QoSQueue) { q.Weight = 16 }},
		"not a priority":    {p, func(q *router.QoSQueue) { q.Priority = 1 }},
		"priority, not a w": {strict, func(*router.QoSQueue) {}},
	} {
		bad := q
		tc.change(&bad)
		if _, err := queueForm(dialogChange[router.QoSQueue]{after: bad, dialog: tc.dialog}); !contains(err, want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}
