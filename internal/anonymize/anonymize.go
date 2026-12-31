// Package anonymize removes personal data from the pages of a router's panel,
// so that they can be shared.
//
// It is an allowlist: a page is split into markup, scripts and text, and each
// word or number is replaced unless it is known to be harmless. Known words are
// in words.txt, which must only contain vocabulary of panels.
//
// A value gets the same replacement wherever it appears.
package anonymize

import (
	"cmp"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// Kind is a class of replaced values.
type Kind string

const (
	Text    Kind = "names and unrecognised text"
	Account Kind = "users, hosts and domains"
	Serial  Kind = "serial numbers"
	SSID    Kind = "WiFi network names"
	Secret  Kind = "passwords and keys"
	MAC     Kind = "MAC addresses"
	IPv4    Kind = "IPv4 addresses"
	IPv6    Kind = "IPv6 addresses"
	Email   Kind = "email and SIP addresses"
	Phone   Kind = "phone numbers"
	Number  Kind = "long numbers"
	Hex     Kind = "hexadecimal strings"
)

// kinds is ordered from the least to the most specific: a value found in
// several places is counted as the most specific one.
var kinds = []Kind{Text, Account, Serial, SSID, Secret, MAC, IPv4, IPv6, Email, Phone, Number, Hex}

// Count is how many different values of a kind were replaced.
type Count struct {
	Kind   Kind `json:"kind"`
	Values int  `json:"values"`
}

// Anonymizer replaces values consistently. Use it for a single set of pages.
type Anonymizer struct {
	fakes map[string]string // by group and original value
	kinds map[string]Kind
	next  map[string]int // last number used in each group

	// secrets are values found where a panel keeps names and keys. They are
	// replaced even inside other text, and even if made of harmless words.
	secrets map[string]bool
	// secretRe matches the secrets that are distinctive enough to be searched
	// inside other text. The others must be the whole text.
	secretRe *regexp.Regexp

	depth int // of nested HTML, scripts and encodings
}

// New returns an Anonymizer that also removes the given secrets.
func New(secrets ...string) *Anonymizer {
	a := &Anonymizer{
		fakes:   map[string]string{},
		kinds:   map[string]Kind{},
		next:    map[string]int{},
		secrets: map[string]bool{},
	}
	for _, s := range secrets {
		a.secret(s, Secret)
	}
	return a
}

// Pages returns the pages without personal data. As a safeguard, pages where a
// replaced value is still found are left out and their names returned.
func (a *Anonymizer) Pages(pages map[string]string) (clean map[string]string, withheld []string) {
	names := make([]string, 0, len(pages))
	for name := range pages {
		names = append(names, name)
	}
	slices.Sort(names)

	// Reading everything first finds the secrets that a page shows as plain
	// text and another as a labelled field.
	for _, name := range names {
		a.document(pages[name])
	}
	a.compileSecrets()

	clean = make(map[string]string, len(pages))
	for _, name := range names {
		clean[name] = a.document(pages[name])
	}
	for _, name := range names {
		if a.leaks(clean[name]) {
			delete(clean, name)
			withheld = append(withheld, name)
		}
	}
	return clean, withheld
}

// Summary counts the replaced values, without revealing them.
func (a *Anonymizer) Summary() []Count {
	n := map[Kind]int{}
	for _, k := range a.kinds {
		n[k]++
	}
	var out []Count
	for _, k := range slices.Backward(kinds) {
		if n[k] > 0 {
			out = append(out, Count{k, n[k]})
		}
	}
	return out
}

func (a *Anonymizer) document(s string) string {
	if t := strings.TrimSpace(s); strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		return a.js(s)
	}
	return a.html(s)
}

// fake returns the replacement of a value. Values of the same group are
// numbered together from 1.
func (a *Anonymizer) fake(group, value string, k Kind, format func(n int) string) string {
	key := group + "\x00" + strings.ToLower(value)
	if old, ok := a.kinds[key]; !ok || slices.Index(kinds, k) > slices.Index(kinds, old) {
		a.kinds[key] = k
	}
	f, ok := a.fakes[key]
	if !ok {
		a.next[group]++
		f = format(a.next[group])
		a.fakes[key] = f
	}
	return f
}

func (a *Anonymizer) sample(value string, k Kind) string {
	if sampleRe.MatchString(value) {
		return value
	}
	return a.fake("text", value, k, func(n int) string { return fmt.Sprintf("sample%d", n) })
}

var (
	sampleRe = regexp.MustCompile(`^sample\d+$`)
	maskRe   = regexp.MustCompile(`^[*•●]+$`)
)

// secret replaces a value whatever it is made of, everywhere.
func (a *Anonymizer) secret(s string, k Kind) string {
	v := strings.TrimSpace(s)
	if v == "" || maskRe.MatchString(v) {
		return s
	}
	if len(v) >= 3 && !sampleRe.MatchString(v) {
		a.secrets[strings.ToLower(v)] = true
	}
	return strings.Replace(s, v, a.sample(v, k), 1)
}

// distinctive reports whether finding s inside other text means anything.
func distinctive(s string) bool {
	return len(s) >= 5 && (!harmless(s) || strings.ContainsAny(s, " _-"))
}

func longestFirst(x, y string) int {
	return cmp.Or(cmp.Compare(len(y), len(x)), cmp.Compare(x, y))
}

func (a *Anonymizer) compileSecrets() {
	var alts []string
	for s := range a.secrets {
		if distinctive(s) {
			alts = append(alts, s)
		}
	}
	if len(alts) == 0 {
		return
	}
	slices.SortFunc(alts, longestFirst)
	for i, s := range alts {
		alts[i] = regexp.QuoteMeta(s)
	}
	a.secretRe = regexp.MustCompile(`(?i)` + strings.Join(alts, "|"))
}

// nested runs f unless values are nested unreasonably deep, in which case it
// replaces all of s.
func (a *Anonymizer) nested(s string, f func(string) string) string {
	if a.depth > 12 {
		return a.sample(s, Text)
	}
	a.depth++
	defer func() { a.depth-- }()
	return f(s)
}

// split replaces the matches of re with replace, and the rest of s with rest.
// A match that replace does not accept belongs to the rest.
func split(s string, re *regexp.Regexp, replace func(string) (string, bool), rest func(string) string) string {
	if re == nil {
		return rest(s)
	}
	var b strings.Builder
	last := 0
	for _, m := range re.FindAllStringIndex(s, -1) {
		r, ok := replace(s[m[0]:m[1]])
		if !ok {
			continue
		}
		if m[0] > last {
			b.WriteString(rest(s[last:m[0]]))
		}
		b.WriteString(r)
		last = m[1]
	}
	if last < len(s) {
		b.WriteString(rest(s[last:]))
	}
	return b.String()
}

func (a *Anonymizer) withoutSecrets(s string, rest func(string) string) string {
	return split(s, a.secretRe, func(m string) (string, bool) { return a.sample(m, Text), true }, rest)
}

// leaks looks for replaced values in an anonymised page.
func (a *Anonymizer) leaks(page string) bool {
	fakes := map[string]bool{}
	for _, f := range a.fakes {
		fakes[strings.ToLower(f)] = true
	}
	// A simple value, such as a PIN of zeros, may be part of a made-up one.
	var strip []string
	for _, f := range slices.SortedFunc(maps.Keys(fakes), longestFirst) {
		if len(f) >= 8 {
			strip = append(strip, f, "\n")
		}
	}
	stripper := strings.NewReplacer(strip...)
	forms := []string{page, html.UnescapeString(page), unpercent(page)}
	for i, f := range forms {
		forms[i] = stripper.Replace(strings.ToLower(f))
	}
	found := func(v string) bool {
		return slices.ContainsFunc(forms, func(f string) bool { return strings.Contains(f, v) })
	}
	for s := range a.secrets {
		if distinctive(s) && !fakes[s] && found(s) {
			return true
		}
	}
	for key, k := range a.kinds {
		_, v, _ := strings.Cut(key, "\x00")
		if fakes[v] {
			continue
		}
		switch k {
		case MAC:
			for _, sep := range []string{"", ":", "-"} {
				if found(joinPairs(v, sep)) {
					return true
				}
			}
		case Email:
			if found(v) {
				return true
			}
		}
	}
	return false
}

var percentRe = regexp.MustCompile(`(?i)(?:%u[0-9a-f]{4}|%[0-9a-f]{2})+`)

// unpercent decodes URL encoding, including that of JavaScript's escape, and
// leaves alone what is not encoded.
func unpercent(s string) string {
	return percentRe.ReplaceAllStringFunc(s, func(m string) string {
		var b []byte
		for i := 0; i < len(m); {
			if m[i+1] == 'u' || m[i+1] == 'U' {
				b = append(b, string(rune(parseHex(m[i+2:i+6])))...)
				i += 6
				continue
			}
			b = append(b, byte(parseHex(m[i+1:i+3])))
			i += 3
		}
		return decodeLatin1(b)
	})
}

var (
	tagRe    = regexp.MustCompile(`<[A-Za-z/!?]`)
	colorRe  = regexp.MustCompile(`^#(?:[0-9A-Fa-f]{3}|[0-9A-Fa-f]{6})$`)
	fieldRe  = regexp.MustCompile(`[\w.\-]+=[^=&\s"'<>;][^&\s"'<>;]*`)
	urlPart  = regexp.MustCompile(`[^/?&=#]+`)
	urlishRe = regexp.MustCompile(`(?i)^(?:https?:)?\.{0,2}/|^[#?]|\.(?:cgi|html?|asp|js|css|png|gif|jpg|xml|json)\b`)
)

// value anonymises text of any sort: what a page shows, an attribute or a
// string of a script. It looks inside the encodings that it may have.
func (a *Anonymizer) value(s string) string {
	if noText(s) || colorRe.MatchString(s) {
		return s
	}
	return a.nested(s, func(s string) string { return a.withoutSecrets(s, a.plain) })
}

func (a *Anonymizer) plain(s string) string {
	if tagRe.MatchString(s) {
		return a.html(s)
	}
	if d := html.UnescapeString(s); d != s {
		r := a.value(d)
		if r == d {
			return s
		}
		return textEscaper.Replace(r)
	}
	return split(s, fieldRe, a.field, func(s string) string {
		if percentRe.MatchString(s) {
			return split(s, urlPart, a.encoded, a.words)
		}
		return a.words(s)
	})
}

// field handles the fields of a URL or form, such as "ssid=Home".
func (a *Anonymizer) field(s string) (string, bool) {
	name, v, _ := strings.Cut(s, "=")
	k, ok := sensitive(name)
	d := unpercent(v)
	if !ok || setting(d) {
		return "", false
	}
	return a.identifier(name) + "=" + a.secretOrAddress(d, k), true
}

func (a *Anonymizer) encoded(s string) (string, bool) {
	d := unpercent(s)
	if d == s {
		return "", false
	}
	if r := a.value(d); r != d {
		return url.QueryEscape(r), true
	}
	return s, true
}

// words anonymises plain text, one phrase at a time.
func (a *Anonymizer) words(s string) string { return a.scan(s, a.phrases) }

var (
	phraseRe    = regexp.MustCompile(`(?:[^,;|()\[\]{}<>"'=\s:-]|:\S|[ \x{a0}]?-\S|[ \x{a0}]+[^,;|()\[\]{}<>"'=\s\x{a0}:-])+`)
	urlPhraseRe = regexp.MustCompile(`[^,;|()\[\]{}<>"'=\s:/?&#]+`)
)

func (a *Anonymizer) phrases(s string) string {
	re := phraseRe
	if urlishRe.MatchString(s) {
		re = urlPhraseRe
	}
	return split(s, re, func(m string) (string, bool) {
		p := strings.TrimSpace(m)
		if harmless(p) && !a.secrets[strings.ToLower(p)] {
			return m, true
		}
		return strings.Replace(m, p, a.sample(p, Text), 1), true
	}, a.symbols)
}

// symbols are what is left between phrases.
func (a *Anonymizer) symbols(s string) string {
	if noText(s) {
		return s
	}
	return a.sample(s, Text)
}

// identifier anonymises names used by markup and scripts, which are separate
// words rather than phrases.
func (a *Anonymizer) identifier(s string) string {
	return a.withoutSecrets(s, func(s string) string {
		return a.scan(s, func(s string) string {
			return split(s, wordRe, func(w string) (string, bool) {
				if known(w) {
					return w, true
				}
				return a.sample(w, Text), true
			}, a.symbols)
		})
	})
}

// secretOrAddress keeps the format of values that have a recognised one.
func (a *Anonymizer) secretOrAddress(s string, k Kind) string {
	if isAddress(strings.TrimSpace(s)) {
		return a.words(s)
	}
	return a.secret(s, k)
}
