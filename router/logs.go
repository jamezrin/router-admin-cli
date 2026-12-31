package router

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// LogEntry is a line of the system log.
type LogEntry struct {
	// Time is as the router writes it.
	Time    string   `json:"time"`
	Level   LogLevel `json:"level"`
	Message string   `json:"message"`
}

// CategoryLog is a log that the router can narrow to one category. The entries
// themselves do not say which one they belong to.
type CategoryLog interface {
	Lister[LogEntry]
	// ListCategory returns the entries of a category, or an error that names
	// the valid ones. It may change what the router's panel shows meanwhile.
	ListCategory(ctx context.Context, category string) ([]LogEntry, error)
}

// ByCategory returns l as a CategoryLog, or ErrUnsupported. With ErrUntested it
// returns the CategoryLog too, for users who accept the risk.
func ByCategory(l Lister[LogEntry]) (CategoryLog, error) {
	c, ok := l.(CategoryLog)
	switch {
	case !ok:
		return nil, ErrUnsupported
	case !tested(l):
		return c, ErrUntested
	}
	return c, nil
}

// LogLevel is a syslog severity.
type LogLevel string

// LogLevels has every level, from most to least severe.
var LogLevels = []LogLevel{"emergency", "alert", "critical", "error", "warning", "notice", "info", "debug"}

// ParseLogLevel reads a level by its name or a usual abbreviation, such as
// "err", in any case.
func ParseLogLevel(s string) (LogLevel, error) {
	name := strings.ToLower(s)
	switch name {
	case "emerg", "panic":
		name = "emergency"
	case "crit":
		name = "critical"
	case "err":
		name = "error"
	case "warn":
		name = "warning"
	}
	if l := LogLevel(name); slices.Contains(LogLevels, l) {
		return l, nil
	}
	return "", fmt.Errorf("unknown log level %q", s)
}

// AtLeast reports whether l is as severe as min, or more.
func (l LogLevel) AtLeast(min LogLevel) bool {
	return slices.Index(LogLevels, l) <= slices.Index(LogLevels, min)
}
