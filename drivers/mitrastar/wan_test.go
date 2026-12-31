package mitrastar

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	internetDialog = wanDialog + "?wanType=1&wanIA=1,1,1"
	phoneDialog    = wanDialog + "?wanType=0&wanIA=1,1,1"
	tvDialog       = wanDialog + "?wanType=0&wanIA=1,1,2"
)

// fakeWAN serves the pages about the Internet connection, and changes their
// fields like the router does when they are submitted.
type fakeWAN struct {
	pages  map[string]string
	ignore bool // accept writes without applying them
	paths  []string
	forms  []url.Values
}

func newFakeWAN(t testing.TB) *fakeWAN {
	f := &fakeWAN{pages: map[string]string{
		internetDialog: fixture(t, "wan_edit_pppoe.html"),
		phoneDialog:    fixture(t, "wan_edit_ipoe.html"),
		tvDialog:       fixture(t, "wan_edit_ipoe.html"),
	}}
	for _, name := range []string{wanPage, ddnsPage, wanInterfacesPage, tunnelPage, connectionModePage, passthroughPage, wanCountersTable} {
		f.pages[name] = fixture(t, name+".html")
	}
	f.set(tvDialog, map[string]string{
		"RN_Name": "IPTV_interface", "Wan_VID": "2", "RN_IP": "0", "RN_DNS": "0", "RN_IPAddr": "203.0.113.3",
		"RN_PrimaryDns": "203.0.113.8", "RN_SecondaryDns": "203.0.113.9",
	})
	return f
}

func pageOf(r *http.Request) string {
	return strings.TrimPrefix(r.URL.RequestURI(), "/cgi-bin/")
}

func (f *fakeWAN) serves(r *http.Request) bool {
	name := pageOf(r)
	_, ok := f.pages[name]
	return ok || name == wanCountersPage
}

func (f *fakeWAN) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		io.WriteString(w, f.pages[pageOf(r)])
		return
	}
	_ = r.ParseForm()
	f.paths = append(f.paths, pageOf(r))
	f.forms = append(f.forms, r.PostForm)
	if !f.ignore {
		f.apply(pageOf(r), r.PostForm)
	}
}

func (f *fakeWAN) apply(name string, form url.Values) {
	v := form.Get
	check := func(on bool) string {
		if on {
			return "checkbox"
		}
		return ""
	}
	yesNo := map[string]string{"Yes": "1", "No": "0"}
	switch name {
	case wanPage:
		dialog := wanDialog + "?wanType=" + v("wanType") + "&wanIA=" + v("wanIA")
		f.set(dialog, map[string]string{
			"RN_Active": check(v("RN_Active_H") == "1"), "Enable_VLAN": check(v("VLANEnableFlag") == "1"),
			"Wan_VID": v("Wan_VID"), "Wan_Priority": v("Wan_Priority"), "ipVerRadio": v("ipVerRadio"),
			"RN_SelNATMode": v("RN_SelNAT"), "RN_UserName": v("RN_UserName"), "RN_Password": v("RN_Password"),
			"RN_DNS":        map[string]string{"FromISP": "1", "UserDefined": "0"}[v("RN_DNSbtn")],
			"RN_PrimaryDns": v("RN_PrimaryDns"), "RN_SecondaryDns": v("RN_SecondaryDns"),
		})
		if v("RN_AdvformSaveFlag") == "3" {
			f.setVar(dialog, "wan_mtu", v("RN_MTU"))
			f.setVar(dialog, "wan_mru", v("RN_MRU"))
		}
	case wanCountersPage:
		f.pages[wanPage] = strings.Replace(f.pages[wanPage], "203.0.113.1<", "203.0.113.77<", 1)
	case ddnsPage:
		f.set(name, map[string]string{
			"DDNSRadio": yesNo[v("Enable_DyDNS")], "DDNS_IPv6_Radio": yesNo[v("allowIPv6")],
			"SERVICE_provider": v("SERVICE_provider"), "DyDNS_InterfaceSelect": v("sysDNSInterface"),
			"sysDNSHost": v("sysDNSHost"), "sysDNSUser": v("sysDNSUser"), "sysDNSPassword": v("sysDNSPassword"),
		})
	case tunnelPage:
		f.set(name, map[string]string{
			"Name_IPTunnel_Active_Radio": v("Activated"), "Name_IPTunnel_TunnelName": v("TunnelName"), "Name_IPTunnel_Mode": v("Mode"),
			"Name_6in4Tunnel_Mechanism": v("tunnel6in4_Mechanism"), "Name_6in4Tunnel_Dynamic": v("tunnel6in4_Dynamic"),
			"Name_6in4Tunnel_IPv4MaskLen": v("tunnel6in4_IPv4MaskLen"), "Name_6in4Tunnel_Prefix": v("tunnel6in4_Prefix"),
			"Name_6in4Tunnel_Prefix_Length": v("tunnel6in4_Prefix_Length"), "Name_6in4Tunnel_BorderRelayAddress": v("tunnel6in4_BorderRelayAddress"),
			"Name_4in6Tunnel_Dynamic": v("tunnel4in6_Dynamic"), "Name_4in6_RemoteIpv6Address": v("tunnel4in6_RemoteIpv6Address"),
		})
	case connectionModePage:
		f.setVar(name, "mode", v("mode"))
	case passthroughPage:
		f.set(name, map[string]string{"pppToBridge": strings.Replace(v("enableFlag"), "0", "", 1)})
	}
}

// set changes the values of fields. A checkbox is unchecked if its value is "".
func (f *fakeWAN) set(name string, values map[string]string) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(f.pages[name]))
	if err != nil {
		panic(err)
	}
	for field, value := range values {
		sel := doc.Find(fmt.Sprintf(`[name="%s"]`, field))
		if sel.Length() == 0 {
			panic("no field " + field)
		}
		switch kind, _ := sel.Attr("type"); {
		case goquery.NodeName(sel) == "select":
			sel.Find("option").RemoveAttr("selected")
			sel.Find(fmt.Sprintf(`option[value="%s"]`, value)).SetAttr("selected", "")
		case strings.EqualFold(kind, "radio"):
			sel.RemoveAttr("checked")
			sel.Filter(fmt.Sprintf(`[value="%s"]`, value)).SetAttr("checked", "")
		case kind == "checkbox":
			sel.RemoveAttr("checked")
			if value != "" {
				sel.SetAttr("checked", "")
			}
		default:
			sel.SetAttr("value", value)
		}
	}
	if f.pages[name], err = doc.Html(); err != nil {
		panic(err)
	}
}

func (f *fakeWAN) setVar(page, name, value string) {
	re := regexp.MustCompile(`var ` + name + ` = (["'])[^"']*["']`)
	if !re.MatchString(f.pages[page]) {
		panic("no variable " + name)
	}
	f.pages[page] = re.ReplaceAllString(f.pages[page], `var `+name+` = ${1}`+value+`${1}`)
}

// wantForm checks that exactly one form was sent, with exactly these fields.
func wantForm(t *testing.T, f *fakeWAN, page string, want map[string]string) {
	t.Helper()
	if len(f.forms) != 1 || f.paths[0] != page {
		t.Fatalf("posted to %v, want once to %s", f.paths, page)
	}
	got := map[string]string{}
	for k, v := range f.forms[0] {
		if len(v) != 1 {
			t.Errorf("%s was sent %d times", k, len(v))
		}
		got[k] = v[0]
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s: got %q (sent: %v), want %q", k, g, ok, v)
		}
		delete(got, k)
	}
	if len(got) > 0 {
		t.Errorf("sent other fields: %v", got)
	}
}

// overlay returns a copy of base with other values.
func overlay(base map[string]string, other map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range []map[string]string{base, other} {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func openWAN(t *testing.T, f *fakeWAN) *router.Router {
	t.Helper()
	s := newFakeRouter(t)
	s.wan = f
	return open(t, s)
}

func modified[T any](v T, change func(*T)) T {
	change(&v)
	return v
}
