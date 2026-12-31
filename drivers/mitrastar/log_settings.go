package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	logSettingsPage = "logSet.cgi"
	maxLogText      = 127 // the size of the text fields
	logLocal        = "Local"
	logRemote       = "LocalAndRemote"
)

// logCategories are in the order of the page. Each has a checkbox, a field that
// repeats it, and a level.
var logCategories = []struct {
	name, checkbox, field, level string
	// hidden ones are sent back as they are. The page does not show them, as
	// they do nothing on this model.
	hidden bool
}{
	{name: "wan-dhcp", checkbox: "chk_wan_DHCP", field: "cate_wanDHCP", level: "wan_DHCP_Level"},
	{name: "ether", checkbox: "chk_ETHER", field: "cate_ether", level: "ETHER", hidden: true},
	{name: "ppp", checkbox: "chk_PPP", field: "cate_ppp", level: "PPP"},
	{name: "system", checkbox: "chk_System_Maintenance", field: "cate_maintenance", level: "sys_maintenance"},
	{name: "remote-management", checkbox: "chk_Remote_Management", field: "cate_remote", level: "remote_management"},
	{name: "tr069", checkbox: "chk_TR069", field: "cate_tr069", level: "TR069"},
	{name: "ntp", checkbox: "chk_ntp", field: "cate_ntp", level: "ntp"},
	{name: "ddns", checkbox: "chk_ddns", field: "cate_ddns", level: "ddns"},
	{name: "nat", checkbox: "chk_nat", field: "cate_nat", level: "nat"},
	{name: "firewall", checkbox: "chk_Firewall", field: "cate_firewall", level: "firewall"},
	{name: "dhcp-server", checkbox: "chk_DHCPSrv", field: "cate_DHCPSrv", level: "DHCP_Srv"},
	{name: "wlan", checkbox: "chk_wlan", field: "cate_wlan", level: "wlan"},
	{name: "internet", checkbox: "chk_internet", field: "cate_internet", level: "internet"},
	{name: "upnp", checkbox: "chk_upnp", field: "cate_upnp", level: "upnp"},
	{name: "dos", checkbox: "chk_DoSSrv", field: "cate_DoS", level: "DoS", hidden: true},
	{name: "voip", checkbox: "chk_Voip", field: "cate_Voip", level: "VoIP"},
}

// choice pairs a name with what the router calls it.
type choice struct{ name, value string }

type choices []choice

var (
	logLevels = choices{
		{"all", "all"}, {"emergency", "emerg"}, {"alert", "alert"}, {"critical", "crit"}, {"error", "err"},
		{"warning", "warn"}, {"notice", "notice"}, {"info", "info"}, {"debug", "debug"},
	}
	mailSchedules = choices{
		{"never", "None"}, {"hourly", "Hourly"}, {"daily", "Daily"}, {"weekly", "Weekly"}, {"full", "Full"},
	}
	weekdays = choices{
		{"sunday", "0"}, {"monday", "1"}, {"tuesday", "2"}, {"wednesday", "3"}, {"thursday", "4"},
		{"friday", "5"}, {"saturday", "6"},
	}
)

func (c choices) name(value string) (string, bool) {
	i := slices.IndexFunc(c, func(x choice) bool { return x.value == value })
	if i < 0 {
		return "", false
	}
	return c[i].name, true
}

func (c choices) value(name string) (string, bool) {
	i := slices.IndexFunc(c, func(x choice) bool { return x.name == name })
	if i < 0 {
		return "", false
	}
	return c[i].value, true
}

// chosenName returns the name of the selected option of a list.
func (p *page) chosenName(name string, c choices) string {
	value := p.optionOrFirst(name)
	s, ok := c.name(value)
	if !ok {
		p.fail("%s has an unknown value %q", name, value)
	}
	return s
}

// optionOrFirst returns the value of the selected option of a list, or the first one
// as browsers do.
func (p *page) optionOrFirst(name string) string {
	all := p.doc.Find(`select[name="` + name + `"] option`)
	o := all.Filter("[selected]")
	if o.Length() == 0 {
		o = all
	}
	v, ok := o.First().Attr("value")
	if !ok {
		p.fail("list %s not found", name)
	}
	return v
}

func (p *page) hasOption(name, value string) bool {
	return p.doc.Find(`select[name="`+name+`"] option[value="`+value+`"]`).Length() > 0
}

// logSettings implements router.Setting.
type logSettings struct{ writer }

func (l logSettings) Get(ctx context.Context) (router.LogSettings, error) {
	s, _, err := l.read(ctx)
	return s, err
}

func (l logSettings) read(ctx context.Context) (router.LogSettings, *page, error) {
	p, err := l.page(ctx, logSettingsPage)
	if err != nil {
		return router.LogSettings{}, nil, err
	}
	s := router.LogSettings{Enabled: p.checked("logActive"), Mail: p.logMail()}
	switch mode := p.optionOrFirst("logMode"); mode {
	case logLocal:
	case logRemote:
		s.Server = netip.AddrPortFrom(p.addr("log server", p.input("logIpAddress")), p.port(p.input("logPort")))
	default:
		p.fail("unknown log mode %q", mode)
	}
	for _, c := range logCategories {
		if !c.hidden {
			s.Categories = append(s.Categories, router.LogCategory{Name: c.name, Enabled: p.checked(c.checkbox), Level: p.chosenName(c.level, logLevels)})
		}
	}
	return s, p, p.err
}

func (p *page) logMail() router.LogMail {
	m := router.LogMail{
		Server:   p.input("LogSettings_mailServer"),
		From:     p.input("LogSettings_sendLogFrom"),
		To:       p.input("LogSettings_sendLogTo"),
		Subject:  p.input("LogSettings_mailSubject"),
		Login:    p.checked("SMTP_AuthenticationActive"),
		User:     p.input("LogSettings_user"),
		Password: router.NewSecret(p.input("LogSettings_password")),
		Schedule: p.chosenName("LogSettings_ScheduleSelect", mailSchedules),
		Clear:    p.input("LogSettings_ClearLog_Flag") == "1",
	}
	if m.User != "" && m.Password == (router.Secret{}) {
		m.Password = router.HiddenSecret() // there may be one that the page does not show
	}
	hour, minute := p.input("LogSettings_Hour"), p.input("LogSettings_Minute")
	if m.Schedule == "weekly" {
		m.Day = p.chosenName("LogSettings_DaySelect", weekdays)
	}
	if m.Schedule == "weekly" || m.Schedule == "daily" {
		m.Time = fmt.Sprintf("%02d:%02d", p.atoi("hour", hour), p.atoi("minute", minute))
	}
	return m
}

func (l logSettings) Check(ctx context.Context, e router.Edit[router.LogSettings]) error {
	_, err := l.prepare(ctx, e)
	return err
}

func (l logSettings) Apply(ctx context.Context, e router.Edit[router.LogSettings]) error {
	form, err := l.prepare(ctx, e)
	if err != nil {
		return err
	}
	return l.post(ctx, "/cgi-bin/"+logSettingsPage, form)
}

func (l logSettings) prepare(ctx context.Context, e router.Edit[router.LogSettings]) (url.Values, error) {
	if e.Before == nil || e.After == nil {
		return nil, errEmptyEdit
	}
	now, p, err := l.read(ctx)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(now, *e.Before) {
		return nil, router.ErrStale
	}
	a := *e.After
	form := url.Values{
		"logSetting_H":                 {"1"},
		"active":                       {bit(a.Enabled)},
		"logMode":                      {logLocal},
		"serverIP":                     {""},
		"serverPort":                   {""},
		"LogSettings_sendAlarmLogTo":   {p.input("LogSettings_sendAlarmLogTo")},
		"LogSettings_AlarmLogInterval": {p.input("LogSettings_AlarmLogInterval")},
	}
	if a.Server != (netip.AddrPort{}) {
		if !a.Server.IsValid() || a.Server.Port() == 0 || a.Server.Addr().Zone() != "" {
			return nil, errors.New("the log server must be an IP address and a port")
		}
		form.Set("logMode", logRemote)
		form.Set("serverIP", a.Server.Addr().String())
		form.Set("serverPort", strconv.Itoa(int(a.Server.Port())))
	}
	if err := setLogCategories(form, p, a.Categories); err != nil {
		return nil, err
	}
	if err := setLogMail(form, p, a.Mail, now.Mail); err != nil {
		return nil, err
	}
	return form, p.err
}

func setLogCategories(form url.Values, p *page, all []router.LogCategory) error {
	i := 0
	for _, c := range logCategories {
		on, level := p.checked(c.checkbox), p.optionOrFirst(c.level)
		if !c.hidden {
			if i >= len(all) || all[i].Name != c.name {
				return fmt.Errorf("the log category %s is missing or out of place", c.name)
			}
			var ok bool
			if level, ok = logLevels.value(all[i].Level); !ok {
				return fmt.Errorf("%s: unknown log level %q", c.name, all[i].Level)
			}
			on = all[i].Enabled
			i++
		}
		form.Set(c.field, bit(on))
		form.Set(c.level, level)
	}
	if i != len(all) {
		return errors.New("there are unknown log categories")
	}
	return nil
}

func setLogMail(form url.Values, p *page, m, now router.LogMail) error {
	password, known := m.Password.Reveal()
	if !known {
		return errors.New("the router does not show the mail password, and would lose it: give it again")
	}
	// What did not change goes back as it is, as the page does.
	if m != now {
		if err := checkLogMail(m); err != nil {
			return err
		}
	}
	schedule, ok := mailSchedules.value(m.Schedule)
	if !ok || !p.hasOption("LogSettings_ScheduleSelect", schedule) {
		return fmt.Errorf("the router cannot send the log %q", m.Schedule)
	}
	day, at := "0", time.Time{}
	if m.Schedule == "weekly" {
		if day, ok = weekdays.value(m.Day); !ok {
			return fmt.Errorf("%q is not a day of the week", m.Day)
		}
	} else if m.Day != "" {
		return errors.New("only a weekly mail has a day")
	}
	if m.Schedule == "weekly" || m.Schedule == "daily" {
		var err error
		if at, err = time.Parse("15:04", m.Time); err != nil || len(m.Time) != len("15:04") {
			return fmt.Errorf("%q is not a time such as 08:30", m.Time)
		}
	} else if m.Time != "" {
		return errors.New("only a daily or weekly mail has a time")
	}

	for name, v := range map[string]string{
		"LogSettings_mailServer":     m.Server,
		"LogSettings_mailSubject":    m.Subject,
		"LogSettings_sendLogFrom":    m.From,
		"LogSettings_sendLogTo":      m.To,
		"SMTP_Authentication_Flag":   bit(m.Login),
		"LogSettings_user":           m.User,
		"LogSettings_password":       password,
		"LogSettings_ScheduleSelect": schedule,
		"LogSettings_DaySelect":      day,
		"LogSettings_Hour":           strconv.Itoa(at.Hour()),
		"LogSettings_Minute":         strconv.Itoa(at.Minute()),
		"LogSettings_ClearLog_Flag":  bit(m.Clear),
	} {
		form.Set(name, v)
	}
	return nil
}

func checkLogMail(m router.LogMail) error {
	password, _ := m.Password.Reveal()
	for _, f := range []field{{"server", m.Server}, {"sender", m.From}, {"recipient", m.To}, {"subject", m.Subject}, {"user", m.User}, {"password", password}} {
		if err := checkLogText(f.value); err != nil {
			return fmt.Errorf("mail %s: %w", f.name, err)
		}
	}
	if (m.User == "") != (password == "") {
		return errors.New("the mail login needs a user and a password")
	}
	if m.Server == "" {
		return nil
	}
	if err := router.CheckHost(m.Server); err != nil {
		return fmt.Errorf("mail server: %w", err)
	}
	for _, f := range []field{{"sender", m.From}, {"recipient", m.To}} {
		if a, err := mail.ParseAddress(f.value); err != nil || a.Address != f.value {
			return fmt.Errorf("mail %s: %q is not an email address", f.name, f.value)
		}
	}
	return nil
}

// checkLogText refuses what could break the page, which shows the text inside
// of an attribute. The error does not repeat the text, as it may be a password.
func checkLogText(s string) error {
	if len(s) > maxLogText {
		return fmt.Errorf("it has more than %d characters", maxLogText)
	}
	for _, c := range s {
		if c < ' ' || c > '~' || strings.ContainsRune(`"<>&\`, c) {
			return errors.New(`it can only have ASCII characters other than " < > & \`)
		}
	}
	return nil
}
