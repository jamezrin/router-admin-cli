package cli

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

const syslogPort = 514

// logActionCmds are the subcommands of logs that do more than showing it.
func (a *app) logActionCmds() []*cobra.Command {
	none := func(use, short, what string, pick func(*router.Router) router.Action[router.None, router.None]) *cobra.Command {
		var w writeFlags
		return w.register(&cobra.Command{
			Use: use, Short: short, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runAction(a, cmd, w, action[router.None, router.None]{pick: pick, describe: func(router.None) string { return what }}, router.None{})
			},
		})
	}
	export := downloadCmd(a, "export", "Save the whole log to a file",
		func(r *router.Router) router.Downloader { return r.System.LogExport }, nil)
	return []*cobra.Command{
		none("clear", "Erase the log", "erase the log",
			func(r *router.Router) router.Action[router.None, router.None] { return r.System.LogClear }),
		none("email", "Send the log by email now", "send the log by email",
			func(r *router.Router) router.Action[router.None, router.None] { return r.System.LogEmail }),
		export,
		a.logSetCmd(),
		getCmd(a, "settings", "Show what is logged and where it is sent", pickLogSettings, logSettingsTable),
	}
}

func pickLogSettings(r *router.Router) router.Reader[router.LogSettings] { return r.System.LogSettings }

func logSettingsTable(s router.LogSettings) [][]string {
	rows := [][]string{{"Logging", onOff(s.Enabled)}, {"Syslog server", logServer(s)}}
	m := s.Mail
	rows = append(rows, []string{"Mail server", dash(m.Server)})
	if m.Server != "" {
		rows = append(rows,
			[]string{"Mail from", dash(m.From)},
			[]string{"Mail to", dash(m.To)},
			[]string{"Mail subject", dash(m.Subject)},
			[]string{"Mail login", yesNo(m.Login)},
			[]string{"Mail user", dash(m.User)},
			[]string{"Mail password", dash(m.Password.String())},
			[]string{"Mail schedule", mailSchedule(m)},
			[]string{"Clear once sent", yesNo(m.Clear)})
	}
	for _, c := range s.Categories {
		rows = append(rows, []string{"Level of " + c.Name, categoryLevel(c)})
	}
	return rows
}

func logServer(s router.LogSettings) string {
	if !s.Server.IsValid() {
		return "-"
	}
	return s.Server.String()
}

func mailSchedule(m router.LogMail) string {
	return strings.Join(strings.Fields(m.Schedule+" "+m.Day+" "+m.Time), " ")
}

func categoryLevel(c router.LogCategory) string {
	if !c.Enabled {
		return "off"
	}
	return c.Level
}

// describeLogSettings is a line, so that both sides of a change fit.
func describeLogSettings(s router.LogSettings) string {
	parts := []string{"logging " + onOff(s.Enabled), "syslog server " + logServer(s)}
	m := s.Mail
	parts = append(parts, fmt.Sprintf("mail server %s, from %s, to %s, subject %q, login %s, user %s, %s, clear %s",
		dash(m.Server), dash(m.From), dash(m.To), m.Subject, yesNo(m.Login), dash(m.User), mailSchedule(m), yesNo(m.Clear)))
	levels := make([]string, len(s.Categories))
	for i, c := range s.Categories {
		levels[i] = c.Name + "=" + categoryLevel(c)
	}
	return strings.Join(append(parts, strings.Join(levels, " ")), "; ")
}

// logFlags describe log settings on the command line.
type logFlags struct {
	enabled, local bool
	server         string
	port           uint16
	levels         []string
	mail           router.LogMail
	password       secretFlag
	noLogin        bool
}

func (f *logFlags) register(cmd *cobra.Command) {
	v := cmd.Flags()
	v.BoolVar(&f.enabled, "enabled", true, "log at all")
	v.StringVar(&f.server, "server", "", "also send the log to the syslog server at this IP address")
	v.Uint16Var(&f.port, "port", syslogPort, "UDP port of the syslog server")
	v.BoolVar(&f.local, "local", false, "stop sending the log to a syslog server")
	v.StringArrayVar(&f.levels, "level", nil, "category=level, or category=off; can be repeated")
	v.StringVar(&f.mail.Server, "mail-server", "", "SMTP server, or an empty one to stop sending the log by email")
	v.StringVar(&f.mail.From, "mail-from", "", "address of the sender")
	v.StringVar(&f.mail.To, "mail-to", "", "address of the recipient")
	v.StringVar(&f.mail.Subject, "mail-subject", "", "subject of the mail")
	v.StringVar(&f.mail.User, "mail-user", "", "user of the SMTP server")
	f.password.register(cmd, "mail-password", "the password of the SMTP server")
	v.BoolVar(&f.noLogin, "mail-no-login", false, "do not log in to the SMTP server, and forget its user and password")
	v.StringVar(&f.mail.Schedule, "mail-schedule", "", "never, hourly, daily or weekly")
	v.StringVar(&f.mail.Day, "mail-day", "", "day of a weekly mail, such as monday")
	v.StringVar(&f.mail.Time, "mail-time", "", "time of a daily or weekly mail, such as 08:30")
	v.BoolVar(&f.mail.Clear, "mail-clear", false, "clear the log once sent")
	cmd.MarkFlagsMutuallyExclusive("server", "local")
	cmd.MarkFlagsMutuallyExclusive("port", "local")
	cmd.MarkFlagsMutuallyExclusive("mail-user", "mail-no-login")
	cmd.MarkFlagsOneRequired("enabled", "server", "port", "local", "level", "mail-server", "mail-from", "mail-to", "mail-subject",
		"mail-user", "mail-password", "mail-password-file", "mail-no-login", "mail-schedule", "mail-day", "mail-time", "mail-clear")
}

// apply sets on s the fields whose flags were given.
func (f *logFlags) apply(cmd *cobra.Command, s *router.LogSettings, password router.Secret, hasPassword bool) error {
	set := cmd.Flags().Changed
	if set("enabled") {
		s.Enabled = f.enabled
	}
	if f.local {
		s.Server = netip.AddrPort{}
	}
	if set("server") || set("port") {
		addr, port := s.Server.Addr(), cmp.Or(s.Server.Port(), syslogPort)
		if set("server") {
			var err error
			if addr, err = netip.ParseAddr(f.server); err != nil {
				return fmt.Errorf("--server: %q is not an IP address", f.server)
			}
		}
		if set("port") {
			port = f.port
		}
		if !addr.IsValid() {
			return errors.New("--port needs --server, as there is no syslog server yet")
		}
		s.Server = netip.AddrPortFrom(addr, port)
	}
	s.Categories = slices.Clone(s.Categories) // the current settings share it
	for _, l := range f.levels {
		if err := setLevel(s.Categories, l); err != nil {
			return fmt.Errorf("--level: %w", err)
		}
	}

	m := &s.Mail
	for name, field := range map[string]struct {
		to   *string
		from string
	}{
		"mail-server":   {&m.Server, f.mail.Server},
		"mail-from":     {&m.From, f.mail.From},
		"mail-to":       {&m.To, f.mail.To},
		"mail-subject":  {&m.Subject, f.mail.Subject},
		"mail-schedule": {&m.Schedule, f.mail.Schedule},
		"mail-day":      {&m.Day, f.mail.Day},
		"mail-time":     {&m.Time, f.mail.Time},
	} {
		if set(name) {
			*field.to = field.from
		}
	}
	if set("mail-schedule") {
		// What the new schedule does not use.
		if m.Schedule != "weekly" && !set("mail-day") {
			m.Day = ""
		}
		if m.Schedule != "weekly" && m.Schedule != "daily" && !set("mail-time") {
			m.Time = ""
		}
	}
	if set("mail-user") {
		m.User, m.Login = f.mail.User, true
	}
	if hasPassword {
		m.Password, m.Login = password, true
	}
	if f.noLogin {
		m.User, m.Password, m.Login = "", router.Secret{}, false
	}
	if set("mail-clear") {
		m.Clear = f.mail.Clear
	}
	return nil
}

// setLevel applies "category=level" to all, which it changes.
func setLevel(all []router.LogCategory, s string) error {
	name, level, _ := strings.Cut(s, "=")
	i := slices.IndexFunc(all, func(c router.LogCategory) bool { return c.Name == name })
	if i < 0 {
		names := make([]string, len(all))
		for i, c := range all {
			names[i] = c.Name
		}
		return fmt.Errorf("%q is not one of: %s", name, strings.Join(names, ", "))
	}
	switch level {
	case "":
		return fmt.Errorf("%q has no level", s)
	case "off":
		all[i].Enabled = false
	default:
		all[i].Enabled, all[i].Level = true, level
	}
	return nil
}

func (a *app) logSetCmd() *cobra.Command {
	var (
		w writeFlags
		f logFlags
	)
	cmd := &cobra.Command{
		Use: "set", Short: "Change the given log settings", Args: cobra.NoArgs,
		Example: `  router-admin logs set --server 192.168.1.10
  router-admin logs set --level firewall=warning --level wlan=off`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			password, given, err := f.password.read(cmd)
			if err != nil {
				return err
			}
			return editSetting(a, cmd, w, pickLogSettings, describeLogSettings, func(s *router.LogSettings) error {
				return f.apply(cmd, s, password, given)
			})
		},
	}
	f.register(cmd)
	return w.register(cmd)
}
