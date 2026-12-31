package mitrastar

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

// fakeDialog imitates a list of the native interface. It keeps what was sent
// and writes it back into the fields of the saved dialog.
type fakeDialog struct {
	table, dialog string // fixtures
	target        string // page that receives forms
	edit, remove  string // functions that the rows call
	index         string // parameter with the index of the item
	first         int    // index of the first item
	delete        string // field with the index of the item to delete
	// script has the variables of the dialog that say which item it edits, and
	// what they are changed to, with %d for the index.
	script map[string]string
	// fields are the names in the dialog of those that are sent with another one.
	fields map[string]string
	order  string // field with the position, if order matters

	rows []url.Values
}

// fakeDialogs are all the lists, by the name of their feature.
type fakeDialogs struct {
	t      testing.TB
	lists  map[string]*fakeDialog
	pages  map[string]string // single pages, by name
	ignore bool              // accept writes without applying them
	forms  []string
}

func newFakeDialogs(t testing.TB) *fakeDialogs {
	form := func(s string) url.Values {
		v, err := url.ParseQuery(s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	return &fakeDialogs{
		t: t,
		lists: map[string]*fakeDialog{
			"ipv4": {
				table: "static_route_list.cgi", dialog: routes4Target, target: routes4Target,
				edit: "editClick", remove: "deleteClick", index: "editnum", delete: "delnum",
				rows: []url.Values{
					form("SRouteDestAddr=10.8.0.0&SRouteSubnetMask=255.255.0.0&SRouteGatewayAddr=192.168.1.40&SRouteMetric=2&SRouteInterface=InternetGatewayDevice.LANDevice.1.LANHostConfigManagement.IPInterface.1"),
					form("SRouteDestAddr=198.51.100.7&SRouteSubnetMask=255.255.255.255&SRouteGatewayAddr=0.0.0.0&SRouteMetric=0&SRouteInterface=InternetGatewayDevice.WANDevice.1.WANConnectionDevice.1.WANPPPConnection.1"),
				},
			},
			"ipv6": {
				table: "ipv6_static_route_list.cgi", dialog: routes6Target, target: routes6Target,
				edit: "editClick", remove: "deleteClick", index: "editnum", delete: "delnum",
				rows: []url.Values{form("SRouteDestAddr=2001:db8:5::&SRouteSubnetMask=48&SRouteGatewayAddr=fe80::1&Route_IfName_Index=br0")},
			},
			"dns": {
				table: "dns_route_list.cgi", dialog: dnsRouteTarget, target: dnsRouteTarget,
				edit: "editClick", remove: "deleteClick", index: "editnum", delete: "delnum",
				script: map[string]string{`editIndex = ""`: `editIndex = "%d"`},
				rows:   []url.Values{form("DnsRouteDomain=example.com&DnsRouteSubnetMask=255.255.254.0&DnsRouteInterface=1_1_0_2")},
			},
			"queues": {
				table: queuesPage, dialog: "queue_add.cgi", target: queuesPage,
				edit: "doEdit", remove: "doDel", index: "index", first: 1, delete: "delidx",
				script: map[string]string{`action = "add"`: `action = "edit"`},
				fields: map[string]string{"WebQueuePriority": "WebQueuePriority original_pri"},
				rows: []url.Values{
					form("QueueNameTxt=voice&WebQueueActiveCfg=Active&WebQueueInterface=WAN&WebQueuePriority=7&WebQueueRate=512"),
					form("QueueNameTxt=bulk&WebQueueActiveCfg=&WebQueueInterface=WAN&WebQueuePriority=0&WebQueueRate="),
				},
			},
			"shapers": {
				table: shapersPage, dialog: "shaper_add.cgi", target: shapersPage,
				edit: "doEdit", remove: "doDel", index: "index", first: 1, delete: "delidx",
				script: map[string]string{`action = "add"`: `action = "edit"`},
				rows:   []url.Values{form("WebShaperActiveCfg=Active&WebShaperRate=20000&WebShaperInterface=InternetGatewayDevice.LANDevice.1.WLANConfiguration.6")},
			},
			"classes": {
				table: classesPage, dialog: "qos_class_add.cgi", target: classesPage,
				edit: "doEdit", remove: "doDel", index: "index", first: 1, delete: "delidx",
				script: map[string]string{`actionflag = "add"`: `actionflag = "edit"`},
				fields: map[string]string{
					"className": "classNameTxt", "active": "ClassActiveCheck", "classOrder": "ClassOrderSel", "dscpAction": "dscpMarkSel",
					"dscpMark": "dscpValTxt", "vlanTagAction": "VlanSel", "vlanMark": "vlanValTxt", "EthPriMark": "EthPriMarkSelect",
				},
				order: "classOrder",
				rows: []url.Values{
					form("className=phone&active=1&classOrder=1&ToQueueSel=1&dscpAction=0&dscpMark=46&vlanTagAction=-1&EthPriMark=-1&EtherTypeActiveCheck=1&EtherSel=0" +
						"&IPProtoActiveCheck=1&ProtoSel=17&DestPortActiveCheck=1&DestPortTxt=5060&DestPortRangeTxt=5061&SrcIPActiveCheck=1&SrcIPTxt=192.168.1.0&SrcIPMaskTxt=255.255.255.0&SrcIPExcludeCheck=1"),
					form("className=tv&active=0&classOrder=2&ToQueueSel=2&dscpAction=-1&vlanTagAction=1&vlanMark=2&EthPriMark=4&FromInterfaceActiveCheck=1" +
						"&FromInterfaceSel=InternetGatewayDevice.LANDevice.1.LANEthernetInterfaceConfig.2&EtherTypeActiveCheck=0&EtherSel=0&ProtoSel=6&EthPriSel=0&SrcMACTxt=02:00:00:00:00:99"),
				},
			},
		},
		pages: map[string]string{qosPage: fixture(t, qosPage+".html"), queuesPage: fixture(t, queuesPage+".html")},
	}
}

func (f *fakeDialogs) serves(path string) bool {
	path = strings.TrimPrefix(path, "/cgi-bin/")
	for _, l := range f.lists {
		if path == l.table || path == l.dialog {
			return true
		}
	}
	return f.pages[path] != ""
}

func (f *fakeDialogs) serve(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	page := strings.TrimPrefix(r.URL.Path, "/cgi-bin/")
	if r.Method == http.MethodPost {
		f.forms = append(f.forms, r.PostForm.Encode())
		if !f.ignore {
			f.write(page, r.PostForm)
		}
		return
	}
	for _, l := range f.lists {
		switch page {
		case l.table:
			fmt.Fprint(w, f.tableOf(l))
			return
		case l.dialog:
			// All the queues are for the WAN.
			wan := fmt.Sprintf("wanifcnt = %d", len(f.lists["queues"].rows))
			fmt.Fprint(w, strings.Replace(f.dialogOf(l, r.Form.Get(l.index)), "wanifcnt = 0", wan, 1))
			return
		}
	}
	fmt.Fprint(w, f.pages[page])
}

func (f *fakeDialogs) write(page string, v url.Values) {
	switch {
	case v.Get("Submit") != "":
		checked := map[string]string{"1": "checked", "0": ""}[v.Get("QoS_Active")]
		f.pages[page] = fmt.Sprintf(`<input type="checkbox" id="QoS_Active" %s><input name="WebWanManagUpStreamRate" value="%s"><span id="WebWanManagUpStreamUnit">kbps</span>`,
			checked, v.Get("WebWanManagUpStreamRate"))
		return
	case v.Get("saveflag") == "SchedulerChange":
		s := strings.NewReplacer(" checked", "", `VALUE="SP">`, `VALUE="`+v.Get("scheduler")+`">`).Replace(f.pages[page])
		f.pages[page] = strings.Replace(s, `id="scheduler_`+v.Get("scheduler")+`"`, `id="scheduler_`+v.Get("scheduler")+`" checked`, 1)
		return
	}
	for _, l := range f.lists {
		if l.target != page {
			continue
		}
		if n, err := strconv.Atoi(v.Get(l.delete)); err == nil {
			l.rows = slices.Delete(l.rows, n-l.first, n-l.first+1)
			l.sort(nil)
			return
		}
		n, err := strconv.Atoi(v.Get(l.index) + v.Get("QueueObjectIndex") + v.Get("ShaperObjectIndex"))
		if n -= l.first; err != nil || n == len(l.rows) {
			l.rows = append(l.rows, v)
		} else {
			l.rows[n] = v
		}
		l.sort(v)
	}
}

// sort gives new positions to the rows after one took its place. The rows stay
// where they are, as a router may list them in the order they were added.
func (l *fakeDialog) sort(moved url.Values) {
	if l.order == "" {
		return
	}
	var others []url.Values
	for _, r := range l.rows {
		if r.Get("className") != moved.Get("className") {
			others = append(others, r)
		}
	}
	slices.SortStableFunc(others, func(a, b url.Values) int { return strings.Compare(a.Get(l.order), b.Get(l.order)) })
	if n, err := strconv.Atoi(moved.Get(l.order)); err == nil {
		others = slices.Insert(others, n-1, moved)
	}
	for i, r := range others {
		r.Set(l.order, strconv.Itoa(i+1))
	}
}

func (f *fakeDialogs) html(name string) *goquery.Document {
	s, ok := f.pages[name]
	if !ok {
		s = fixture(f.t, name+".html")
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(s))
	if err != nil {
		f.t.Error(err)
	}
	return doc
}

func render(doc *goquery.Document) string {
	s, _ := doc.Html()
	return s
}

func (f *fakeDialogs) tableOf(l *fakeDialog) string {
	doc := f.html(l.table)
	for i := range l.rows {
		doc.Find("table").AppendHtml(fmt.Sprintf(`<tr align="center"><td class="table_font">%d</td><td class="table_font"><div class="i_modify"><ul>`+
			`<li><a href="#" class="edit" title="Edit" onclick="%s(%d);"></a></li><li><a href="#" class="delete" title="Delete" onclick="%s(%[3]d);"></a></li></ul></div></td></tr>`,
			i+1, l.edit, i+l.first, l.remove))
	}
	// Queues that a class uses cannot be removed.
	used := slices.Repeat([]string{"0"}, 18)
	for _, c := range f.lists["classes"].rows {
		n, _ := strconv.Atoi(c.Get("ToQueueSel"))
		used[n-1] = "1"
	}
	return strings.Replace(render(doc), strings.Repeat("0,", 17)+"0", strings.Join(used, ","), 1)
}

func (f *fakeDialogs) dialogOf(l *fakeDialog, index string) string {
	doc := f.html(l.dialog)
	n, err := strconv.Atoi(index)
	n -= l.first
	isNew := err != nil || n < 0 || n >= len(l.rows)
	if l.order != "" {
		f.fillClassDialog(doc, l, isNew)
	}
	if isNew {
		doc.Find("[name=editnum], [name=add_num], [name=ObjectIndex], [name=QueueObjectIndex], [name=ShaperObjectIndex]").SetAttr("value", strconv.Itoa(len(l.rows)+l.first))
		return render(doc)
	}
	for k, v := range l.rows[n] {
		names := k
		if s := l.fields[k]; s != "" {
			names = s
		}
		for name := range strings.FieldsSeq(names) {
			setField(doc, name, v[0])
		}
	}
	doc.Find("[name=editnum], [name=ObjectIndex], [name=QueueObjectIndex], [name=ShaperObjectIndex]").SetAttr("value", index)
	s := render(doc)
	for from, to := range l.script {
		if strings.Contains(to, "%d") {
			to = strings.ReplaceAll(to, "%d", index)
		}
		s = strings.Replace(s, from, to, 1)
	}
	if v := l.rows[n].Get("SRouteInterface"); v != "" {
		_, list, _ := strings.Cut(s, `wanIntf_value = "`)
		at := slices.Index(strings.Split(list, ","), v)
		s = strings.Replace(s, `intf_select_idx = "0"`, fmt.Sprintf(`intf_select_idx = "%d"`, at), 1)
	}
	return s
}

// fillClassDialog adds what depends on the queues and the number of classes.
func (f *fakeDialogs) fillClassDialog(doc *goquery.Document, l *fakeDialog, isNew bool) {
	places := len(l.rows)
	if isNew {
		places++
	}
	doc.Find("#ClassOrderSel").Empty()
	for i := range places {
		doc.Find("#ClassOrderSel").AppendHtml(fmt.Sprintf(`<option value="%[1]d">%[1]d</option>`, i+1))
	}
	queues := f.lists["queues"].rows
	for i, q := range queues {
		doc.Find("#ToQueueSel").AppendHtml(fmt.Sprintf(`<option value="%d">%s</option>`, i+1, q.Get("QueueNameTxt")))
	}
}

func setField(doc *goquery.Document, name, value string) {
	el := doc.Find(`[name="` + name + `"]`)
	switch {
	case el.Is("select"):
		el.Find("option").RemoveAttr("selected")
		if el.Find("option").Length() == 1 {
			return // as the router does
		}
		el.Find("option").FilterFunction(func(_ int, o *goquery.Selection) bool { return o.AttrOr("value", "") == value }).SetAttr("selected", "")
	case el.AttrOr("type", "") == "checkbox":
		el.RemoveAttr("checked")
		if value == "1" || value == "Active" {
			el.SetAttr("checked", "")
		}
	default:
		el.SetAttr("value", value)
	}
}

func openDialogs(t *testing.T) (*router.Router, *fakeDialogs) {
	t.Helper()
	f := newFakeRouter(t)
	return open(t, f), f.dialogs
}

// checkForms makes changes and compares what is sent. Each starts with a new
// router.
func checkForms[T router.Item[T]](t *testing.T, pick func(*router.Router) router.Lister[T], cases map[string]formCase[T]) {
	t.Helper()
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r, f := openDialogs(t)
			ed, err := router.Editable(pick(r))
			if err != nil && err != router.ErrUntested {
				t.Fatalf("got %v", err)
			}
			if err := router.Save(t.Context(), ed, tc.edit); err != nil {
				t.Fatal(err)
			}
			equal(t, list(t, ed), tc.want)
			want, err := url.ParseQuery(tc.form)
			if err != nil {
				t.Fatal(err)
			}
			equal(t, f.forms, []string{want.Encode()})
		})
	}
}

type formCase[T any] struct {
	edit router.Edit[T]
	want []T // the list afterwards
	form string
}

func TestRowsThatCannotBeRecognised(t *testing.T) {
	header := `<table><tr><td id="h"></td></tr>`
	row := `<tr><td><a onclick="editClick(3);"></a><a href="javascript:deleteClick('3')"></a></td></tr>`
	for name, tc := range map[string]struct {
		rows string
		ok   bool
	}{
		"good":        {row, true},
		"no header":   {"</table><table>" + strings.Replace(header, `"h"`, `"x"`, 1), false},
		"no buttons":  {`<tr><td>10.0.0.0</td></tr>`, false},
		"no delete":   {strings.Replace(row, "deleteClick", "other", 1), false},
		"other index": {strings.Replace(row, "'3'", "'4'", 1), false},
		"twice":       {row + row, false},
	} {
		page := header + tc.rows
		if name == "no header" {
			page = tc.rows
		}
		p, err := parsePage("test", page)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.indexes("h", "editClick", "deleteClick"); (p.err == nil) != tc.ok {
			t.Errorf("%s: got %v, %v", name, got, p.err)
		}
	}
}

// The router may answer with the dialog to add an item if it does not
// understand the index.
func TestDialogOfAnotherItem(t *testing.T) {
	r, f := openDialogs(t)
	f.lists["shapers"].script = nil
	s := list(t, r.QoS.Shapers)[0]
	err := router.Save(t.Context(), r.QoS.Shapers.(router.Editor[router.QoSShaper]),
		router.Edit[router.QoSShaper]{Before: &s, After: edited(s, func(s *router.QoSShaper) { s.RateKbps = 1 })})
	if err == nil || !strings.Contains(err.Error(), "edits another item") || len(f.forms) != 0 {
		t.Errorf("got %v after %v", err, f.forms)
	}
}

func TestFullList(t *testing.T) {
	r, f := openDialogs(t)
	l := f.lists["ipv6"]
	for i := range routes6.max - len(l.rows) {
		row := url.Values{"SRouteDestAddr": {fmt.Sprintf("2001:db8:%x::", 100+i)}}
		for k, v := range l.rows[0] {
			if row.Get(k) == "" {
				row[k] = v
			}
		}
		l.rows = append(l.rows, row)
	}
	err := r.Network.StaticRoutes.(router.Editor[router.StaticRoute]).Check(t.Context(), router.Edit[router.StaticRoute]{After: &route6})
	if err == nil || !strings.Contains(err.Error(), "maximum") {
		t.Errorf("got %v", err)
	}
}

func refusal[T any](e router.Edit[T], want string) drivertest.Refusal[T] {
	return drivertest.Refusal[T]{Edit: e, Want: want}
}
