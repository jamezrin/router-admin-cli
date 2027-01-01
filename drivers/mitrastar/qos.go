package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	qosPage     = "qos_general.cgi"
	queuesPage  = "qos_queue.cgi"
	shapersPage = "qos_shaper.cgi"
	maxQueues   = 8 // for each of WAN and LAN
)

func (d device) qos(ctx context.Context) (router.QoSSettings, error) {
	p, err := d.page(ctx, qosPage)
	if err != nil {
		return router.QoSSettings{}, err
	}
	return router.QoSSettings{
		Enabled:      p.checked("QoS_Active"),
		UpstreamKbps: p.kbps("WebWanManagUpStreamRate", "WebWanManagUpStreamUnit"),
	}, p.err
}

// qosSettings implements router.Setting.
type qosSettings struct{ writer }

func (q qosSettings) Get(ctx context.Context) (router.QoSSettings, error) { return q.qos(ctx) }

func (q qosSettings) Check(ctx context.Context, e router.Edit[router.QoSSettings]) error {
	if err := checkSetting(ctx, q, e); err != nil {
		return err
	}
	_, err := formatKbps(e.After.UpstreamKbps)
	return err
}

func (q qosSettings) Apply(ctx context.Context, e router.Edit[router.QoSSettings]) error {
	if err := q.Check(ctx, e); err != nil {
		return err
	}
	rate, err := formatKbps(e.After.UpstreamKbps)
	if err != nil {
		return err
	}
	return q.post(ctx, "/cgi-bin/"+qosPage, url.Values{
		"Submit":                  {"Apply"},
		"QoS_Active":              {bit(e.After.Enabled)},
		"WebWanManagUpStreamRate": {rate},
	})
}

// schedulers are the names that the panel gives them.
var schedulers = map[string]router.SchedulerMode{
	"SP":  router.StrictPriority,
	"WRR": router.WeightedRoundRobin,
}

func (p *page) scheduler() router.SchedulerMode {
	name := p.input("original_scheduler")
	mode, ok := schedulers[name]
	if !ok || !p.checked("scheduler_"+name) {
		p.fail("unknown scheduler")
	}
	return mode
}

// qosScheduler implements router.Setting.
type qosScheduler struct{ writer }

func (q qosScheduler) Get(ctx context.Context) (router.QoSScheduler, error) {
	p, err := q.page(ctx, queuesPage)
	if err != nil {
		return router.QoSScheduler{}, err
	}
	return router.QoSScheduler{Mode: p.scheduler()}, p.err
}

func (q qosScheduler) Check(ctx context.Context, e router.Edit[router.QoSScheduler]) error {
	if err := checkSetting(ctx, q, e); err != nil {
		return err
	}
	_, err := formatScheduler(e.After.Mode)
	return err
}

func (q qosScheduler) Apply(ctx context.Context, e router.Edit[router.QoSScheduler]) error {
	if err := q.Check(ctx, e); err != nil {
		return err
	}
	name, err := formatScheduler(e.After.Mode)
	if err != nil {
		return err
	}
	return q.post(ctx, "/cgi-bin/"+queuesPage, url.Values{"saveflag": {"SchedulerChange"}, "scheduler": {name}})
}

func formatScheduler(m router.SchedulerMode) (string, error) {
	for name, mode := range schedulers {
		if mode == m {
			return name, nil
		}
	}
	return "", fmt.Errorf("unknown scheduler %q", m)
}

var qosQueues = dialogList[router.QoSQueue]{
	noun: "queue", max: 2 * maxQueues,
	table: queuesPage, header: "Name_QueueSeutp_Text",
	edit: "doEdit", remove: "doDel",
	dialog: "queue_add.cgi?index=", blank: "queue_add.cgi", target: queuesPage,
	delete: url.Values{"saveflag": {"delete"}}, indexField: "delidx",
	setID: func(q *router.QoSQueue, id string) { q.ID = id },
	parse: func(p *page) router.QoSQueue {
		q := router.QoSQueue{
			Name:      p.input("QueueNameTxt"),
			Enabled:   p.checked("WebQueueActiveCfg"),
			Interface: p.options("WebQueueInterface", interfaceName).selected().name,
			RateKbps:  p.kbps("WebQueueRate", "RateLimit_Unit_AddNewQueue_text"),
		}
		// The scheduler decides which of them the dialog has.
		if p.has("WebQueueWeight") {
			q.Weight = p.atoi("WebQueueWeight", p.options("WebQueueWeight", nil).selected().value)
		} else {
			q.Priority = p.atoi("WebQueuePriority", p.options("WebQueuePriority", nil).selected().value)
		}
		return q
	},
	form: queueForm,
	checkRemove: func(table *page, x dialogItem[router.QoSQueue]) error {
		used := strings.Split(table.find(queuesUsedRe, "QueueStatus"), ",")
		if table.err != nil {
			return table.err
		}
		if i := x.index - 1; i >= 0 && i < len(used) && strings.Trim(used[i], ` "'`) == "0" {
			return nil
		}
		return fmt.Errorf("the queue %q is in use by a class", x.value.Name)
	},
}

var (
	queuesUsedRe = regexp.MustCompile(`QueueStatus\s*=\s*new Array\(([^)]*)\)`)
	queueUsedRe  = regexp.MustCompile(`InUseQueue\s*=\s*(true|false)`)
	qosNameRe    = regexp.MustCompile(`^[A-Za-z0-9_]{1,32}$`)
)

var errQoSName = errors.New("the name must have 1 to 32 letters, digits or underscores")

func queueForm(c dialogChange[router.QoSQueue]) (url.Values, error) {
	q, p := c.after, c.dialog
	if !qosNameRe.MatchString(q.Name) {
		return nil, errQoSName
	}
	iface, err := p.options("WebQueueInterface", interfaceName).value("interface", q.Interface)
	if err != nil {
		return nil, err
	}
	same := 0
	for _, x := range c.others {
		if x.Name == q.Name {
			return nil, fmt.Errorf("there is already a queue %q", x.Name)
		}
		if (x.Interface == "LAN") == (q.Interface == "LAN") {
			same++
		}
	}
	if same >= maxQueues {
		return nil, fmt.Errorf("the router already has %d queues for %s, its maximum", maxQueues, q.Interface)
	}
	if !q.Enabled && p.find(queueUsedRe, "InUseQueue") == "true" {
		return nil, fmt.Errorf("the queue %q is in use by a class, so it must be enabled", q.Name)
	}
	rate, err := formatKbps(q.RateKbps)
	if err != nil {
		return nil, err
	}
	form := qosForm(c, "action", "QueueObjectIndex")
	form.Set("WebQueueActiveCfg", activeText(q.Enabled))
	form.Set("QueueNameTxt", q.Name)
	form.Set("WebQueueInterface", iface)
	form.Set("WebQueueRate", rate)
	if p.has("WebQueueWeight") {
		if q.Priority != 0 {
			return nil, errors.New("with the weighted scheduler a queue has a weight, not a priority")
		}
		weight, err := p.options("WebQueueWeight", nil).value("weight", strconv.Itoa(q.Weight))
		form.Set("PriorityChange", "0")
		form.Set("WebQueueWeight", weight)
		return form, err
	}
	if q.Weight != 0 {
		return nil, errors.New("with the strict scheduler a queue has a priority, not a weight")
	}
	original := p.input("original_pri")
	priority, err := p.options("WebQueuePriority", nil).value("priority", strconv.Itoa(q.Priority))
	form.Set("PriorityChange", bit(priority != original))
	form.Set("WebQueueOriginalPriority", original)
	form.Set("WebQueuePriority", priority)
	return form, err
}

// qosForm returns the fields that say which item to write: the name of the
// action, which the dialog has in a variable, and the index.
func qosForm[T any](c dialogChange[T], action, index string) url.Values {
	p := c.dialog
	do, i := p.jsVar(action), p.input(index)
	if c.before == nil && do != "add" || c.before != nil && (do == "add" || do == "" || i != strconv.Itoa(c.before.index)) {
		p.fail("the dialog edits another item")
	}
	return url.Values{"saveflag": {do}, index: {i}}
}

func activeText(on bool) string {
	if on {
		return "Active"
	}
	return ""
}

var qosShapers = dialogList[router.QoSShaper]{
	noun: "shaper", max: 30,
	table: shapersPage, header: "Interface_ShaperSeutp_Text",
	edit: "doEdit", remove: "doDel",
	dialog: "shaper_add.cgi?index=", blank: "shaper_add.cgi", target: shapersPage,
	delete: url.Values{"saveflag": {"delete"}}, indexField: "delidx",
	setID: func(s *router.QoSShaper, id string) { s.ID = id },
	parse: func(p *page) router.QoSShaper {
		return router.QoSShaper{
			Interface: p.options("WebShaperInterface", interfaceName).selected().name,
			RateKbps:  p.kbps("WebShaperRate", "WebShaperRateLimitUnit_Text"),
			Enabled:   p.checked("WebShaperActiveCfg"),
		}
	},
	form: shaperForm,
}

func shaperForm(c dialogChange[router.QoSShaper]) (url.Values, error) {
	s, p := c.after, c.dialog
	iface, err := p.options("WebShaperInterface", interfaceName).value("interface", s.Interface)
	if err != nil {
		return nil, err
	}
	if s.RateKbps <= 0 {
		return nil, errors.New("a shaper needs a speed limit")
	}
	for _, x := range c.others {
		if x.Interface == s.Interface {
			return nil, fmt.Errorf("%s already has a shaper", x.Interface)
		}
	}
	form := qosForm(c, "action", "ShaperObjectIndex")
	form.Set("WebShaperActiveCfg", activeText(s.Enabled))
	form.Set("WebShaperInterface", iface)
	form.Set("WebShaperRate", strconv.Itoa(s.RateKbps))
	return form, nil
}
