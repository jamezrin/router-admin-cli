package anonymize

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

type rule struct {
	re      *regexp.Regexp
	replace func(a *Anonymizer, s string) (string, bool)
}

// rules recognise values by their format. Their order matters: an IPv6 address
// may contain an IPv4 one, and both contain numbers.
var rules = []rule{
	{encodedRe, (*Anonymizer).encodedWord},
	{emailRe, (*Anonymizer).email},
	{regexp.MustCompile(`(?i)[0-9a-f]{2}(?:[:-][0-9a-f]{2}){5,}|[0-9a-f]{1,2}(?::[0-9a-f]{1,2}){5}|[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}`), (*Anonymizer).pairs},
	{regexp.MustCompile(`(?i)[0-9a-f]{0,4}(?::[0-9a-f]{0,4})+:\d{1,3}(?:\.\d{1,3}){3}|[0-9a-f]{0,4}(?::[0-9a-f]{0,4}){2,}`), (*Anonymizer).ipv6},
	{regexp.MustCompile(`\d+(?:\.\d+){3,}`), (*Anonymizer).ipv4},
	{regexp.MustCompile(`\+?\(?\d{2,}\)?(?:(?:[ .+\-\x{a0}]|%2[0BDbd]){1,3}\(?\d{2,}\)?)+`), (*Anonymizer).spacedNumber},
	{regexp.MustCompile(`[\p{L}\p{N}]{5,}`), (*Anonymizer).longNumber},
}

// isAddress reports whether s is just an IP, MAC or email address.
func isAddress(s string) bool {
	if _, err := netip.ParseAddr(s); err == nil {
		return true
	}
	_, err := net.ParseMAC(s)
	return err == nil || emailRe.FindString(s) == s
}

var emailRe = regexp.MustCompile(`[^\s<>"'@,;:=/()&?]+(?::[^\s<>"'@,;:=/()&?]+)?@[^\s<>"'@,;:=/()&?]+`)

// scan replaces the values that have a recognised format, and leaves the rest
// of the text to rest.
func (a *Anonymizer) scan(s string, rest func(string) string) string {
	for i := len(rules) - 1; i >= 0; i-- {
		r, next := rules[i], rest
		rest = func(s string) string {
			return split(s, r.re, func(m string) (string, bool) { return r.replace(a, m) }, next)
		}
	}
	return rest(s)
}

// encodedRe matches words with encoded characters, where decoding was not
// expected.
var encodedRe = regexp.MustCompile(`(?i)[\p{L}\p{N}]*(?:(?:&#(?:x[0-9a-f]+|\d+);?|%u[0-9a-f]{4}|%[0-9a-f]{2}|\\u[0-9a-f]{4}|\\x[0-9a-f]{2})[\p{L}\p{N}]*)+`)

func (a *Anonymizer) encodedWord(s string) (string, bool) {
	d := s
	for range 4 {
		d = unquote(`"` + unpercent(html.UnescapeString(d)) + `"`)
	}
	if d == s || harmless(d) && len(notDigitRe.ReplaceAllString(d, "")) <= 4 {
		return "", false
	}
	return a.sample(d, Text), true
}

func (a *Anonymizer) email(s string) (string, bool) {
	return a.fake("email", s, Email, func(n int) string { return fmt.Sprintf("user%d@example.com", n) }), true
}

var notHexRe = regexp.MustCompile(`[^0-9A-Fa-f]`)

// pairs handles MAC addresses, and longer strings written in the same way.
func (a *Anonymizer) pairs(s string) (string, bool) {
	sep := notHexRe.FindString(s)
	digits := notHexRe.ReplaceAllString(s, "")
	if sep != "." {
		digits = ""
		for _, p := range notHexRe.Split(s, -1) {
			digits += strings.Repeat("0", 2-len(p)) + p
		}
	}
	if len(digits) != 12 {
		return joinPairs(a.hex(digits), sep), true
	}
	r := a.mac(digits)
	if sep == "." {
		return r[:4] + "." + r[4:8] + "." + r[8:], true
	}
	return joinPairs(r, sep), true
}

// mac replaces the 12 digits of a MAC address.
func (a *Anonymizer) mac(digits string) string {
	l := strings.ToLower(digits)
	if strings.Trim(l, "0") == "" || strings.Trim(l, "f") == "" || strings.HasPrefix(l, "01005e") {
		return digits
	}
	return matchCase(digits, a.fake("mac", l, MAC, func(n int) string { return fmt.Sprintf("020000%06x", n) }))
}

func (a *Anonymizer) hex(digits string) string {
	if strings.Trim(digits, "0") == "" || strings.Trim(strings.ToLower(digits), "f") == "" {
		return digits
	}
	return matchCase(digits, a.fake("hex", digits, Hex, func(n int) string { return fmt.Sprintf("%0*x", len(digits), n) }))
}

func matchCase(original, s string) string {
	if original != strings.ToLower(original) {
		return strings.ToUpper(s)
	}
	return s
}

func joinPairs(s, sep string) string {
	var out []string
	for len(s) > 2 {
		out = append(out, s[:2])
		s = s[2:]
	}
	return strings.Join(append(out, s), sep)
}

func (a *Anonymizer) ipv4(s string) (string, bool) {
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return "", false
	}
	b := ip.As4()
	n := binary.BigEndian.Uint32(b[:])
	mask, wildcard := ^n&(^n+1) == 0, n&(n+1) == 0
	if mask || wildcard || b[0] == 0 || ip.IsLoopback() || ip.IsMulticast() {
		return s, true
	}
	base, local := localNetwork(ip)
	if !local {
		return a.fake("ipv4", s, IPv4, func(n int) string {
			// The ranges reserved for documentation, then a larger one.
			switch {
			case n < 255:
				return fmt.Sprintf("203.0.113.%d", n)
			case n < 509:
				return fmt.Sprintf("198.51.100.%d", n-254)
			}
			return fmt.Sprintf("198.18.%d.%d", (n-509)/256%256, (n-509)%256)
		}), true
	}
	subnet := fmt.Sprintf("%d.%d.%d", b[0], b[1], b[2])
	fake := subnet
	if subnet != "192.168.0" && subnet != "192.168.1" { // factory defaults
		fake = a.fake("subnet "+base, subnet, IPv4, func(n int) string {
			if base == "192.168" {
				return fmt.Sprintf("192.168.%d", n+1)
			}
			p := netip.MustParseAddr(base + ".0.0").As4()
			return fmt.Sprintf("%d.%d.%d", p[0], int(p[1])+n/256, n%256)
		})
	}
	// The network, its usual gateway and its broadcast address say nothing.
	if b[3] <= 1 || b[3] == 255 {
		return fmt.Sprintf("%s.%d", fake, b[3]), true
	}
	return a.fake("hosts of "+subnet, s, IPv4, func(n int) string { return fmt.Sprintf("%s.%d", fake, n+1) }), true
}

// localNetwork returns the first half of the range of private addresses that
// ip belongs to.
func localNetwork(ip netip.Addr) (string, bool) {
	for base, p := range map[string]netip.Prefix{
		"10.0":    netip.MustParsePrefix("10.0.0.0/8"),
		"100.64":  netip.MustParsePrefix("100.64.0.0/10"),
		"169.254": netip.MustParsePrefix("169.254.0.0/16"),
		"172.16":  netip.MustParsePrefix("172.16.0.0/12"),
		"192.168": netip.MustParsePrefix("192.168.0.0/16"),
	} {
		if p.Contains(ip) {
			return base, true
		}
	}
	return "", false
}

func (a *Anonymizer) ipv6(s string) (string, bool) {
	ip, err := netip.ParseAddr(s)
	prefix := false
	if err != nil {
		// Panels also show the first half of an address by itself.
		if strings.Count(s, ":") < 3 {
			return "", false
		}
		if ip, err = netip.ParseAddr(strings.TrimRight(s, ":") + "::"); err != nil {
			return a.sample(s, IPv6), true
		}
		prefix = true
	}
	if ip.Is4In6() {
		v4, _ := a.ipv4(ip.Unmap().String())
		return "::ffff:" + v4, true
	}
	b := ip.As16()
	high, low := binary.BigEndian.Uint64(b[:8]), binary.BigEndian.Uint64(b[8:])
	switch {
	case high == 0 && low <= 1:
		return s, true
	case ip.IsMulticast() && low <= 0xffffff: // others contain part of a MAC
		return s, true
	}
	subnet := "fe80"
	switch {
	case ip.IsMulticast():
		subnet = "ff02"
	case ip.IsPrivate():
		subnet = a.subnet6(high, "fd00")
	case !ip.IsLinkLocalUnicast():
		subnet = a.subnet6(high, "2001:db8")
	}
	switch {
	case prefix:
		return subnet, true
	case low == 0:
		return subnet + "::", true
	}
	return a.fake("hosts of "+subnet, ip.String(), IPv6, func(n int) string { return fmt.Sprintf("%s::%x", subnet, n) }), true
}

func (a *Anonymizer) subnet6(high uint64, base string) string {
	return a.fake("subnet "+base, strconv.FormatUint(high, 16), IPv6, func(n int) string {
		return fmt.Sprintf("%s%s:%x", base, strings.Repeat(":0", 2-strings.Count(base, ":")), n)
	})
}

var (
	notDigitRe = regexp.MustCompile(`\D`)
	dateRe     = regexp.MustCompile(`^(?:\d{4}[.-]\d{2}[.-]\d{2}|\d{2}[.-]\d{2}[.-]\d{4})(?: \d{2})?$`)
)

// spacedNumber handles phone numbers and others written in groups.
func (a *Anonymizer) spacedNumber(s string) (string, bool) {
	digits := notDigitRe.ReplaceAllString(unpercent(s), "")
	if len(digits) < 9 && !(s[0] == '+' && len(digits) > 6) || dateRe.MatchString(s) {
		return "", false
	}
	return a.number(digits), true
}

// harmlessNumbers are limits and durations found in the scripts of any panel.
var harmlessNumbers = map[string]bool{
	"65534": true, "65535": true, "65536": true, "86400": true, "604800": true, "16777215": true,
	"16777216": true, "2147483647": true, "2147483648": true, "4294967295": true, "4294967296": true,
}

var (
	roundRe    = regexp.MustCompile(`^(?:\d{1,2}0{3,6}|0+|(?i:f+))$`)
	alphabetRe = regexp.MustCompile(`(?i)^(?:(?:0123456789|abcdefghijklmnopqrstuvwxyz|abcdef)+)$`)
	digitRunRe = regexp.MustCompile(`\d{5,}`)
	hexRe      = regexp.MustCompile(`^[0-9A-Fa-f]{12,}$`)
)

// longNumber handles numbers and hexadecimal strings without separators.
func (a *Anonymizer) longNumber(s string) (string, bool) {
	switch {
	case harmlessNumbers[s] || roundRe.MatchString(s) || alphabetRe.MatchString(s) && len(s) > 6:
		return s, true
	case isDigits(s):
		return a.number(s), true
	case hexRe.MatchString(s) && digitRunOrMix(s):
		if len(s) == 12 {
			return a.mac(s), true
		}
		return a.hex(s), true
	}
	return "", false
}

func digitRunOrMix(s string) bool { return strings.ContainsAny(s, "0123456789") }

func (a *Anonymizer) number(digits string) string {
	k := Number
	if len(digits) == 9 && strings.ContainsRune("6789", rune(digits[0])) || strings.HasPrefix(digits, "34") && len(digits) == 11 {
		k = Phone
	}
	// Each length is numbered apart, so that the replacement keeps it.
	return a.fake(fmt.Sprintf("number%d", len(digits)), digits, k, func(n int) string {
		return fmt.Sprintf("1%0*d", len(digits)-1, n)
	})
}

func parseHex(s string) uint64 {
	n, _ := strconv.ParseUint(s, 16, 32)
	return n
}

func decodeLatin1(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}
