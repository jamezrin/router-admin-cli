package mitrastar

import (
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func pickLogs(r *router.Router) router.Reader[router.LogSettings] { return r.System.LogSettings }

// savedLogs are the settings of the saved page.
func savedLogs() router.LogSettings {
	s := router.LogSettings{Enabled: true, Mail: router.LogMail{Login: true, Schedule: "never"}}
	for _, name := range []string{"wan-dhcp", "ppp", "system", "remote-management", "tr069", "ntp", "ddns", "nat", "firewall",
		"dhcp-server", "wlan", "internet", "upnp", "voip"} {
		s.Categories = append(s.Categories, router.LogCategory{Name: name, Enabled: true, Level: "all"})
	}
	return s
}

func logs(change func(*router.LogSettings)) *router.LogSettings {
	s := savedLogs()
	change(&s)
	return &s
}

func setRemote(s *router.LogSettings) { s.Server = netip.MustParseAddrPort("192.168.1.10:514") }

func setMail(s *router.LogSettings) {
	s.Mail = router.LogMail{Server: "smtp.example.com", From: "router@example.com", To: "me@example.com", Subject: "Router log",
		Login: true, User: "me", Password: router.NewSecret("mail pass"), Schedule: "weekly", Day: "monday", Time: "08:05", Clear: true}
}

// withLogs applies writes to the page as the router would.
func withLogs(t testing.TB) func(*fakePanel) {
	return func(f *fakePanel) {
		f.onPost = func(path string, form url.Values) string {
			values := map[string]string{"logMode": form.Get("logMode"), "logIpAddress": form.Get("serverIP"), "logPort": form.Get("serverPort"),
				"DoS": form.Get("DoS")}
			for name := range form {
				if strings.HasPrefix(name, "LogSettings_") {
					values[name] = form.Get(name)
				}
			}
			page := fixture(t, logSettingsPage+".html")
			check := func(name string, on bool) {
				page = strings.Replace(page, `id="`+name+`" type="checkbox" checked`, `id="`+name+`" type="checkbox" `, 1)
				if on {
					page = strings.Replace(page, `id="`+name+`" type="checkbox"`, `id="`+name+`" type="checkbox" checked`, 1)
				}
			}
			check("logActive", form.Get("active") == "1")
			check("SMTP_AuthenticationActive", form.Get("SMTP_Authentication_Flag") == "1")
			for _, c := range logCategories {
				check(c.checkbox, form.Get(c.field) == "1")
				values[c.level] = form.Get(c.level)
			}
			f.pages[path] = fill(t, page, values)
			return ""
		}
	}
}

func TestLogSettings(t *testing.T) {
	now := savedLogs()
	equal(t, get(t, saved(t, nil).System.LogSettings), now)

	refused := func(want string, change func(*router.LogSettings)) drivertest.Refusal[router.LogSettings] {
		return drivertest.Refusal[router.LogSettings]{Edit: router.Edit[router.LogSettings]{Before: &now, After: logs(change)}, Want: want}
	}
	mail := func(change func(*router.LogMail)) func(*router.LogSettings) {
		return func(s *router.LogSettings) {
			setMail(s)
			change(&s.Mail)
		}
	}
	drivertest.RunSetting(t, panelSuite(withLogs(t)), pickLogs, drivertest.Edits[router.LogSettings]{
		Valid: map[string]router.Edit[router.LogSettings]{
			"remote": {Before: &now, After: logs(setRemote)},
			"mail":   {Before: &now, After: logs(setMail)},
			"levels": {Before: &now, After: logs(func(s *router.LogSettings) {
				s.Enabled = false
				s.Categories[0].Enabled = false
				s.Categories[13].Level = "warning"
			})},
		},
		Stale: router.Edit[router.LogSettings]{Before: logs(setRemote), After: &now},
		Refused: map[string]drivertest.Refusal[router.LogSettings]{
			"no port":          refused("a port", func(s *router.LogSettings) { s.Server = netip.MustParseAddrPort("192.168.1.10:0") }),
			"unknown level":    refused("level", func(s *router.LogSettings) { s.Categories[0].Level = "loud" }),
			"missing category": refused("missing", func(s *router.LogSettings) { s.Categories = s.Categories[1:] }),
			"extra category":   refused("unknown log categories", func(s *router.LogSettings) { s.Categories = append(s.Categories, router.LogCategory{Name: "x"}) }),
			"no recipient":     refused("recipient", mail(func(m *router.LogMail) { m.To = "" })),
			"bad server":       refused("mail server", mail(func(m *router.LogMail) { m.Server = "smtp example" })),
			"markup":           refused("subject", mail(func(m *router.LogMail) { m.Subject = `"><b>` })),
			"long text":        refused("127", mail(func(m *router.LogMail) { m.Subject = strings.Repeat("a", 128) })),
			"hidden password":  refused("give it again", mail(func(m *router.LogMail) { m.Password = router.HiddenSecret() })),
			"no password":      refused("a password", mail(func(m *router.LogMail) { m.Password = router.Secret{} })),
			"bad day":          refused("day of the week", mail(func(m *router.LogMail) { m.Day = "someday" })),
			"bad time":         refused("time", mail(func(m *router.LogMail) { m.Time = "8:05" })),
			"day not used":     refused("weekly", mail(func(m *router.LogMail) { m.Schedule = "daily" })),
			"schedule of others": refused("full", func(s *router.LogSettings) {
				s.Mail.Schedule = "full" // the page of this model does not offer it
			}),
		},
	})
}

func TestLogSettingsForm(t *testing.T) {
	f := newFakePanel(t)
	withLogs(t)(f)
	s, _ := router.Changeable(f.open(t).System.LogSettings)
	now := savedLogs()
	if err := router.SaveSetting(t.Context(), s, router.Edit[router.LogSettings]{Before: &now, After: logs(func(s *router.LogSettings) {
		setRemote(s)
		setMail(s)
		s.Categories[8].Level = "warning"
	})}); err != nil {
		t.Fatal(err)
	}
	wantPosts(t, f, "/cgi-bin/logSet.cgi?DHCP_Srv=all&DoS=all&ETHER=all&"+
		"LogSettings_AlarmLogInterval=0&LogSettings_ClearLog_Flag=1&LogSettings_DaySelect=1&LogSettings_Hour=8&LogSettings_Minute=5&"+
		"LogSettings_ScheduleSelect=Weekly&LogSettings_mailServer=smtp.example.com&LogSettings_mailSubject=Router+log&"+
		"LogSettings_password=mail+pass&LogSettings_sendAlarmLogTo=&LogSettings_sendLogFrom=router%40example.com&"+
		"LogSettings_sendLogTo=me%40example.com&LogSettings_user=me&PPP=all&SMTP_Authentication_Flag=1&TR069=all&VoIP=all&active=1&"+
		"cate_DHCPSrv=1&cate_DoS=0&cate_Voip=1&cate_ddns=1&cate_ether=1&cate_firewall=1&cate_internet=1&cate_maintenance=1&cate_nat=1&"+
		"cate_ntp=1&cate_ppp=1&cate_remote=1&cate_tr069=1&cate_upnp=1&cate_wanDHCP=1&cate_wlan=1&ddns=all&firewall=warn&internet=all&"+
		"logMode=LocalAndRemote&logSetting_H=1&nat=all&ntp=all&remote_management=all&serverIP=192.168.1.10&serverPort=514&"+
		"sys_maintenance=all&upnp=all&wan_DHCP_Level=all&wlan=all")
}

// A stored password that the page does not show must not be erased.
func TestHiddenMailPassword(t *testing.T) {
	f := newFakePanel(t)
	f.pages["/cgi-bin/"+logSettingsPage] = fill(t, fixture(t, logSettingsPage+".html"), map[string]string{"LogSettings_user": "me"})
	s, _ := router.Changeable(f.open(t).System.LogSettings)
	before := get[router.LogSettings](t, s)
	after := before
	setRemote(&after)
	err := router.SaveSetting(t.Context(), s, router.Edit[router.LogSettings]{Before: &before, After: &after})
	if err == nil || !strings.Contains(err.Error(), "give it again") || len(f.posts) != 0 {
		t.Errorf("got %v after %d writes", err, len(f.posts))
	}
}
