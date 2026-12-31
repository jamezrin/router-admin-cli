package mitrastar

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

// fakeForm imitates a page that is one form. It keeps the saved page and puts
// what is posted in its fields.
type fakeForm struct {
	html   string
	store  func(f *fakeForm, v url.Values)
	posted []url.Values
	ignore bool // accept writes without applying them
}

func newLANForms(t testing.TB) map[string]*fakeForm {
	form := func(page string, store func(*fakeForm, url.Values)) *fakeForm {
		return &fakeForm{html: fixture(t, page+".html"), store: store}
	}
	return map[string]*fakeForm{
		aliasPage:    form(aliasPage, storeAlias),
		ipv6LANPage:  form(ipv6LANPage, storeIPv6),
		lanSetupPage: form(lanSetupPage, storeLAN),
	}
}

func (f *fakeForm) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		f.posted = append(f.posted, r.PostForm)
		if !f.ignore {
			f.store(f, r.PostForm)
		}
		return
	}
	w.Write([]byte(f.html))
}

// set puts values in fields, by name.
func (f *fakeForm) set(values map[string]string) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(f.html))
	if err != nil {
		panic(err)
	}
	mark := func(all *goquery.Selection, attr, value string) {
		all.Each(func(_ int, s *goquery.Selection) {
			s.RemoveAttr(attr)
			if s.AttrOr("value", "") == value {
				s.SetAttr(attr, "")
			}
		})
	}
	for name, value := range values {
		field := doc.Find(`[name="` + name + `"]`)
		switch {
		case field.Length() == 0:
			panic("no field " + name)
		case field.Is("select"):
			mark(field.Find("option"), "selected", value)
		case field.AttrOr("type", "") == "radio":
			mark(field, "checked", value)
		default:
			field.SetAttr("value", value)
		}
	}
	if f.html, err = doc.Html(); err != nil {
		panic(err)
	}
}

func storeAlias(f *fakeForm, v url.Values) {
	f.set(map[string]string{
		"LAN_IP_Alias_Enable": v.Get("LAN_IP_Alias_Enable_H"),
		"uiViewAliasIPAddr":   v.Get("uiViewAliasIPAddr"),
		"uiViewAliasNetMask":  v.Get("uiViewAliasNetMask"),
	})
}

func storeIPv6(f *fakeForm, v url.Values) {
	values := map[string]string{
		"linklocal_type":            map[string]string{"0": no, "1": yes}[v.Get("linklocal_type_H")],
		"rs_identifer":              map[string]string{"0": no, "1": yes}[v.Get("rs_identifer_H")],
		"IPv6ULAType":               v.Get("IPv6ULAType"),
		"IPv6LanAddrAssignModeFlag": v.Get("IPv6LanAddrAssignModeFlag_H"),
		"IPv6LanDNSAssignModeFlag":  v.Get("IPv6LanDNSAssignModeFlag_H"),
		"IPv6LanDNSQueryModeFlag":   v.Get("IPv6LanDNSQueryModeFlag_H"),
		"AdvDefaultPreference":      v.Get("AdvDefaultPreference"),
		"MTUDelegateStaticFlag":     v.Get("MTUDelegateStaticFlag_H"),
		"dhcp6sEnableRadio":         v.Get("dhcp6sEnableRadio"),
	}
	for _, name := range ipv6Inputs {
		values[name] = v.Get(name)
	}
	f.set(values)
}

func storeLAN(f *fakeForm, v url.Values) {
	flag := func(name string) string { return yesOrNo(v.Get(name) == "1") }
	values := map[string]string{
		"igmp_snoop_act":      flag("igmp_snoop_act_h"),
		"igmp_quickleave_act": flag("igmp_quickleave_act_h"),
	}
	for _, name := range []string{
		"uiViewIPAddr", "uiViewNetMask", "lan_RIP", "lan_RIP_Dir", "lan_Multicast", "dhcpTypeRadio", "StartIp", "PoolSize",
		"dhcp_LeaseTime", "PrimaryDns", "SecondDns", "ServerIp", "MLG_DNSServer1_LANSetup", "MLG_DNSServer2_LANSetup",
	} {
		values[name] = v.Get(name)
	}
	for _, n := range []string{"", "2"} {
		values["dhcpConSer"+n+"TypeRadio"] = bit(v.Get("dhcpConSer"+n+"Active") == yes)
		for posted, field := range map[string]string{
			"Start": "Start", "End": "End", "SubMask": "SubnetMask", "Gateway": "Gateway", "DNS1": "DNS1", "DNS2": "DNS2",
			"Otp60": "Opt60", "Otp60Type": "Opt60Type", "VendorIdEx": "VendorIdExRadio",
		} {
			values["ConSer"+n+field] = v.Get("conser" + n + posted)
		}
	}
	f.set(values)
	f.html = replaceNth(f.html, `getDhcpOption77\(\)\{`, `if\("([^"]*)" ==`, v.Get("dhcpOption77Active"), v.Get("dhcpOption77Active_2"))
	f.html = replaceNth(f.html, `getDhcpOption77\(\)\{`, `decode\("([^"]*)"\)`, v.Get("conserOtp77"), v.Get("conser2Otp77"))
	f.html = replaceNth(f.html, `getDhcpOption240\(\)\{`, `if\("([^"]*)" ==`, v.Get("dhcpOption240Active"), v.Get("dhcpOption240Active_2"))
	f.html = replaceNth(f.html, `getDhcpOption240\(\)\{`, `decode\("([^"]*)"\)`, v.Get("dhcpOption240Value"), v.Get("dhcpOption240Value_2"))
}

// replaceNth writes values in the first group of the first matches of re after
// start.
func replaceNth(s, start, re string, values ...string) string {
	from := regexp.MustCompile(start).FindStringIndex(s)[1]
	r := regexp.MustCompile(re)
	for _, v := range values {
		m := r.FindStringSubmatchIndex(s[from:])
		s = s[:from+m[2]] + v + s[from+m[3]:]
		from += m[2] + len(v)
	}
	return s
}

// wantPosted checks that the only form posted to a page is that of the page,
// except for some fields.
func wantPosted(t *testing.T, f *fakeForm, untouched url.Values, changes map[string]string) {
	t.Helper()
	if len(f.posted) != 1 {
		t.Fatalf("posted %d forms, want 1", len(f.posted))
	}
	want := url.Values{}
	for name := range untouched {
		want.Set(name, untouched.Get(name))
	}
	for name, value := range changes {
		want.Set(name, value)
	}
	for name := range f.posted[0] {
		if !want.Has(name) {
			t.Errorf("sent %s, which the page does not send", name)
		}
	}
	for name := range want {
		if got := f.posted[0]; got.Get(name) != want.Get(name) || !got.Has(name) {
			t.Errorf("%s: sent %q, want %q", name, got.Get(name), want.Get(name))
		}
	}
}
