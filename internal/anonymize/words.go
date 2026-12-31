package anonymize

import (
	_ "embed"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

//go:embed words.txt
var wordList string

var vocabulary = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(wordList) {
		m[w] = true
	}
	return m
}()

var (
	wordRe = regexp.MustCompile(`[\p{L}\p{M}\p{N}]+`)
	runRe  = regexp.MustCompile(`\p{N}+|[^\p{N}]+`)
	// gluedRe matches names such as MOVISTAR_1234.
	gluedRe = regexp.MustCompile(`\p{L}[_-]\d{4,}|\d{4,}[_-]\p{L}`)
	// termRe matches terms that would be mistaken for those names.
	termRe     = regexp.MustCompile(`(?i)\b(?:iso-8859-\d+|utf-?(?:8|16)|gpt-2742gx4x5 ?v6)\b`)
	shortHexRe = regexp.MustCompile(`^0[xX][0-9A-Fa-f]{1,4}$`)
)

// harmless reports whether every word of s belongs to a panel's vocabulary.
func harmless(s string) bool {
	s = termRe.ReplaceAllString(s, "")
	if gluedRe.MatchString(s) {
		return false
	}
	for _, w := range wordRe.FindAllString(s, -1) {
		if !known(w) {
			return false
		}
	}
	return noText(wordRe.ReplaceAllString(s, ""))
}

// noText reports whether s has only spaces and common punctuation. Other
// symbols, such as emoji, may be part of a name.
func noText(s string) bool {
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			return false
		case r > 0xff && !unicode.IsSpace(r) && !strings.ContainsRune("–—‘’“”•●…€→←\ufeff", r):
			return false
		}
	}
	return true
}

// known reports whether a word is in the vocabulary, is a short number, or
// joins a few of those, as "wlan5Channel" does.
func known(w string) bool {
	if vocabulary[strings.ToLower(w)] || utf8.RuneCountInString(w) == 1 && w[0] < 0x80 {
		return true
	}
	if isDigits(w) {
		return len(w) <= 4
	}
	if shortHexRe.MatchString(w) {
		return true
	}
	numbers, units := 0, 0
	for i, run := range runRe.FindAllString(w, -1) {
		switch {
		case isDigits(run):
			if numbers++; len(run) > 4 || len(run) == 4 && i > 0 {
				return false
			}
		case len(run) == 1:
			// Units and versions, as in "5G" and "v2". The letters that are
			// hexadecimal digits may be part of a key instead.
			if units++; strings.Contains("abcdefABCDEF", run) {
				return false
			}
		case !knownLetters(run):
			return false
		}
	}
	return numbers <= 2 || units == 0 && numbers <= 4
}

// knownLetters accepts words such as WLANKeyIndex.
func knownLetters(w string) bool {
	if vocabulary[strings.ToLower(w)] {
		return true
	}
	single := 0
	for _, p := range splitCase(w) {
		if len(p) == 1 {
			single++
		} else if !vocabulary[strings.ToLower(p)] {
			return false
		}
	}
	return single <= 1
}

func isDigits(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }) < 0
}

// splitCase splits "WLANKeyIndex" into WLAN, Key and Index.
func splitCase(w string) []string {
	r := []rune(w)
	var out []string
	start := 0
	for i := 1; i < len(r); i++ {
		wordStart := unicode.IsUpper(r[i]) && !unicode.IsUpper(r[i-1])
		acronymEnd := unicode.IsUpper(r[i]) && i+1 < len(r) && !unicode.IsUpper(r[i+1])
		if wordStart || acronymEnd {
			out = append(out, string(r[start:i]))
			start = i
		}
	}
	return append(out, string(r[start:]))
}

var (
	settingRe = regexp.MustCompile(`(?i)^(?:|-?\d{1,2}|yes|no|n/a|null|none|on|off|true|false|auto|undefined|(?:en|dis)abled?|open|shared|ascii|hex|wep|(?:wpa[23]?|wpa2wpa3|psk2?|aes|tkip|sae|mixed|ent|[ +/_-])+)$`)

	// A script or form names what it holds.
	sensitiveRes = []struct {
		kind Kind
		re   *regexp.Regexp
	}{
		{SSID, regexp.MustCompile(`(?i)e?ssid`)},
		{Secret, regexp.MustCompile(`(?i)key|psk|pass|pwd|secret|token|wep|community|clave|contrase|pin(?:_|\b|code|num)`)},
		{Serial, regexp.MustCompile(`(?i)serial|imei|imsi|iccid|gponsn|\bsn\b`)},
		{Account, regexp.MustCompile(`(?i)user|usuario|host|account|login|phone|mail|domain|dev_?name|telef`)},
	}
	// insensitiveRe matches names that are about a secret, but do not hold it.
	insensitiveRe = regexp.MustCompile(`(?i)bssid|msg|message|err|alert|title|label|text$|img|image|url|html|len|type|mode|idx|index|count|enable|active|status|state|class|style|src|href|colou?r|check|interval|timer|time|onkey|keypress|keycode|keyup|keydown|location|cgi`)
)

// sensitive reports whether something called name holds personal data.
func sensitive(name string) (Kind, bool) {
	if insensitiveRe.MatchString(name) {
		return "", false
	}
	for _, s := range sensitiveRes {
		if s.re.MatchString(name) {
			return s.kind, true
		}
	}
	return "", false
}

// setting reports whether s is an option that says nothing about the user.
func setting(s string) bool { return settingRe.MatchString(strings.TrimSpace(s)) }
