package router

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
)

// RemoteService is a way to reach the router itself, such as its web panel or
// SSH. The list of services is fixed: they can be changed, but not added or
// removed.
type RemoteService struct {
	// Name is unique, such as "http", "https", "ssh", "snmp", "dns" or "ping".
	Name string `json:"name"`
	// LAN and WAN tell from where the service answers.
	LAN bool `json:"lan"`
	WAN bool `json:"wan"`
	// Port is 0 for a service that has none.
	Port uint16 `json:"port,omitempty"`
	// Trusted are the only addresses it answers to, or empty for any.
	Trusted AddrRanges `json:"trusted"`
}

func (s RemoteService) WithoutID() RemoteService { return s }

// RemoteSwitch is the general switch of remote management.
type RemoteSwitch struct {
	Enabled bool `json:"enabled"`
}

// AddrRange is a range of addresses, both ends included.
type AddrRange struct{ From, To netip.Addr }

// ParseAddrRange reads "192.168.1.10" or "192.168.1.10-192.168.1.20".
func ParseAddrRange(s string) (AddrRange, error) {
	first, last, ok := strings.Cut(s, "-")
	if !ok {
		last = first
	}
	from, err := netip.ParseAddr(strings.TrimSpace(first))
	if err != nil {
		return AddrRange{}, fmt.Errorf("%q is not an address or range of addresses", s)
	}
	to, err := netip.ParseAddr(strings.TrimSpace(last))
	if err != nil || from.BitLen() != to.BitLen() || to.Less(from) {
		return AddrRange{}, fmt.Errorf("%q is not an address or range of addresses", s)
	}
	return AddrRange{from, to}, nil
}

func (r AddrRange) String() string {
	if r.From == r.To {
		return r.From.String()
	}
	return r.From.String() + "-" + r.To.String()
}

// AddrRanges is a list of ranges that can be compared, so that it can be part
// of an Item. The zero value is empty.
type AddrRanges struct{ text string }

// NewAddrRanges returns a list of valid ranges.
func NewAddrRanges(ranges ...AddrRange) AddrRanges {
	parts := make([]string, len(ranges))
	for i, r := range ranges {
		parts[i] = r.String()
	}
	return AddrRanges{strings.Join(parts, ",")}
}

// ParseAddrRanges reads ranges separated by commas.
func ParseAddrRanges(s string) (AddrRanges, error) {
	if strings.TrimSpace(s) == "" {
		return AddrRanges{}, nil
	}
	var out []AddrRange
	for part := range strings.SplitSeq(s, ",") {
		r, err := ParseAddrRange(strings.TrimSpace(part))
		if err != nil {
			return AddrRanges{}, err
		}
		out = append(out, r)
	}
	return NewAddrRanges(out...), nil
}

// List returns the ranges, or an empty slice.
func (l AddrRanges) List() []AddrRange {
	out := []AddrRange{}
	if l.text == "" {
		return out
	}
	for part := range strings.SplitSeq(l.text, ",") {
		r, _ := ParseAddrRange(part) // it was a range before
		out = append(out, r)
	}
	return out
}

func (l AddrRanges) String() string { return l.text }

func (l AddrRanges) MarshalJSON() ([]byte, error) {
	out := []string{}
	for _, r := range l.List() {
		out = append(out, r.String())
	}
	return json.Marshal(out)
}
