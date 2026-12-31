package router

import "net/netip"

// LogSettings say what the router logs and where it sends it.
type LogSettings struct {
	Enabled bool `json:"enabled"`
	// Server is a syslog server that also receives the log, if valid.
	Server     netip.AddrPort `json:"server,omitzero"`
	Categories []LogCategory  `json:"categories"`
	Mail       LogMail        `json:"mail"`
}

// LogCategory is a part of the router with its own log settings.
type LogCategory struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	// Level is "all" or the least severe level that is logged.
	Level string `json:"level"`
}

// LogMail sends the log by email.
type LogMail struct {
	Server   string `json:"server"` // empty if it is not sent
	From     string `json:"from"`
	To       string `json:"to"`
	Subject  string `json:"subject"`
	Login    bool   `json:"login"` // whether the server needs User and Password
	User     string `json:"user"`
	Password Secret `json:"password"`
	// Schedule is "never", "hourly", "daily", "weekly" or, on some routers,
	// "full".
	Schedule string `json:"schedule"`
	Day      string `json:"day,omitempty"`  // such as "monday", only if weekly
	Time     string `json:"time,omitempty"` // such as "08:30", only if daily or weekly
	Clear    bool   `json:"clear"`          // whether to clear the log once sent
}
