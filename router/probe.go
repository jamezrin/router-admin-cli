package router

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

// Probe is what a ping or a traceroute run by the router needs. Their results
// are lines of text.
type Probe struct {
	// Host is an IP address or a host name. Drivers must check it with
	// CheckHost, as the router may pass it to a shell.
	Host string `json:"host"`
	// IPv6 is implied by an IPv6 address.
	IPv6 bool `json:"ipv6"`
}

const maxHostName = 253

var hostLabelRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// CheckHost reports whether s is an IP address without a zone or a host name as
// in RFC 1123. Such names have nothing that a shell could interpret, and cannot
// be taken for an option.
func CheckHost(s string) error {
	if a, err := netip.ParseAddr(s); err == nil && a.Zone() == "" {
		return nil
	}
	labels := strings.Split(s, ".")
	last := labels[len(labels)-1]
	// A numeric last label is a mistyped address, never a name.
	ok := len(s) <= maxHostName && strings.Trim(last, "0123456789") != ""
	for _, l := range labels {
		ok = ok && hostLabelRe.MatchString(l)
	}
	if !ok {
		return fmt.Errorf("%q is not an IP address or a host name", s)
	}
	return nil
}
