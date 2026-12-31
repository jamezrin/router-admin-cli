package anonymize

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	jsTokenRe = regexp.MustCompile(`^(?:` + strings.Join([]string{
		`[ \t\r\f\x{a0}]+`,
		`//[^\n]*`,
		`/\*(?s:.*?)(?:\*/|$)`,
		`"(?:[^"\\\n]|\\(?s:.))*(?:"|)`,
		`'(?:[^'\\\n]|\\(?s:.))*(?:'|)`,
		"`(?:[^`\\\\]|\\\\(?s:.))*(?:`|)",
		`\d[\p{L}\p{N}_.]*`,
		`[\p{L}_$](?:[\p{L}\p{M}\p{N}_$]|\\u[0-9a-fA-F]{4})*`,
		`[=!]==?|[<>]=|=>|&&|\|\||\+\+|--|[-+*%&|^]=`,
	}, "|") + `)`)
	jsRegexpRe = regexp.MustCompile(`^/(?:[^/\\\n\[]|\\.|\[(?:[^\]\\\n]|\\.)*\])+/[a-z]*`)
	cssURLRe   = regexp.MustCompile(`(?i)url\([^)"']+`)
	cssColorRe = regexp.MustCompile(`&?#[0-9A-Fa-f]{3}(?:[0-9A-Fa-f]{3})?\b`)
)

// js anonymises a script. It does not need to understand it: a script that is
// split wrongly loses more of its words, not fewer.
func (a *Anonymizer) js(s string) string { return a.nested(s, a.script) }

// css anonymises a style sheet, whose syntax is close enough to a script's.
func (a *Anonymizer) css(s string) string {
	return split(s, cssURLRe, func(u string) (string, bool) { return u[:4] + a.value(u[4:]), true }, func(s string) string {
		return split(s, cssColorRe, func(c string) (string, bool) { return c, c[0] == '#' }, a.js)
	})
}

func (a *Anonymizer) script(s string) string {
	var (
		b    strings.Builder
		c    jsContext
		prev string // the last token that is not a space or comment
	)
	for len(s) > 0 {
		tok := jsTokenRe.FindString(s)
		if tok == "" || tok[0] == '/' && len(tok) == 1 {
			_, n := utf8.DecodeRuneInString(s)
			tok = s[:n]
		}
		if s[0] == '/' && !strings.HasPrefix(s, "//") && !strings.HasPrefix(s, "/*") && startsRegexp(prev) {
			if re := jsRegexpRe.FindString(s); re != "" {
				tok = re
			}
		}
		s = s[len(tok):]
		first, _ := utf8.DecodeRuneInString(tok)
		switch {
		case tok == "\n":
			c.newline(prev)
			b.WriteString(tok)
			continue
		case unicode.IsSpace(first):
			b.WriteString(tok)
			continue
		case strings.HasPrefix(tok, "//"), strings.HasPrefix(tok, "/*"):
			b.WriteString(tok[:2] + a.withoutSecrets(tok[2:], func(s string) string { return a.scan(s, a.js) }))
			continue
		case first == '"' || first == '\'' || first == '`':
			b.WriteString(a.jsString(tok, c.holder()))
			c.name(unquote(tok), prev)
		case first == '/' && len(tok) > 1:
			b.WriteString(a.jsRegexp(tok))
		case first >= '0' && first <= '9':
			b.WriteString(a.jsNumber(tok, c.holder()))
		case unicode.IsLetter(first) || first == '_' || first == '$':
			b.WriteString(a.identifier(tok))
			c.name(tok, prev)
		default:
			b.WriteString(a.symbols(tok))
			c.operator(tok, prev)
		}
		prev = tok
	}
	return b.String()
}

// startsRegexp reports whether a slash after the token prev is not a division.
func startsRegexp(prev string) bool {
	switch prev {
	case "", "return", "typeof", "case":
		return true
	}
	last, _ := utf8.DecodeLastRuneInString(prev)
	return !unicode.IsLetter(last) && !unicode.IsNumber(last) && !strings.ContainsRune("_$)]}\"'`", last)
}

// jsContext follows which variable, property or field gets each value.
type jsContext struct {
	names  []string // of the expression being read
	target string   // what is being assigned
	level  int      // of brackets at which target was found
	depth  int      // of brackets now
	call   int      // depth of a function call in what is being assigned
	option bool     // in a ?: or a case
}

func (c *jsContext) name(s, prev string) {
	if prev != "." && prev != "(" && prev != "[" {
		c.names = nil
	}
	if s == "case" || s == "default" {
		c.option = true
	}
	c.names = append(c.names, s)
}

func (c *jsContext) assign(target string, level int) {
	c.target, c.level, c.call, c.names = target, level, 0, nil
}

// holder returns the name of what holds the value being read, if known. The
// arguments of a function, such as an element's id, are not that value.
func (c *jsContext) holder() string {
	if c.call > 0 {
		return ""
	}
	return c.target
}

func (c *jsContext) operator(op, prev string) {
	switch op {
	case ".":
	case "(", "[":
		c.depth++
		// Such as $("#ssid").val("Home").
		switch first, _ := utf8.DecodeRuneInString(prev); {
		case op == "(" && prev == "val":
			c.assign(strings.Join(c.names, "."), c.depth)
		case op == "(" && c.call == 0 && prev != "Array" && (unicode.IsLetter(first) || first == '$'):
			c.call = c.depth
		}
	case ")", "]":
		c.depth--
		if c.depth < c.call {
			c.call = 0
		}
		if c.depth < c.level {
			c.target = ""
		}
	case "=", "+=":
		c.assign(strings.Join(c.names, "."), c.depth)
	case "?":
		c.option, c.names = true, nil
	case ":":
		if !c.option && len(c.names) > 0 {
			c.assign(c.names[len(c.names)-1], c.depth)
		}
		c.option = false
	case ",":
		if c.depth <= c.level {
			c.target = ""
		}
		c.names = nil
	case ";", "{", "}":
		*c = jsContext{}
	default:
		c.names = nil
	}
}

// newline ends a statement that has no semicolon.
func (c *jsContext) newline(prev string) {
	last, _ := utf8.DecodeLastRuneInString(prev)
	if c.depth <= c.level && (unicode.IsLetter(last) || unicode.IsNumber(last) || strings.ContainsRune("\"'`)]", last)) {
		c.target = ""
	}
}

// codeRe matches strings that refer to parts of the panel.
var codeRe = regexp.MustCompile(`^(?:[#.]|\.{0,2}/)[\w./?=&#:-]*$`)

func (a *Anonymizer) jsString(tok, target string) string {
	quote := tok[:1]
	closed := len(tok) > 1 && strings.HasSuffix(tok, quote)
	v := unquote(tok)
	var r string
	k, ok := sensitive(target)
	switch {
	case ok && !setting(v) && !noText(v) && !tagRe.MatchString(v) && !codeRe.MatchString(v):
		r = a.secretOrAddress(v, k)
	default:
		r = a.value(v)
	}
	if r == v {
		return tok
	}
	r = quote + jsEscaper.Replace(r)
	if closed {
		r += quote
	}
	return r
}

var jsEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `'`, `\'`, "`", "\\`", "\n", `\n`, "\r", `\r`, "</", `<\/`, "\u2028", `\u2028`, "\u2029", `\u2029`)

func (a *Anonymizer) jsNumber(tok, target string) string {
	if k, ok := sensitive(target); ok && !setting(tok) {
		a.secret(tok, k)
		return a.number(notDigitRe.ReplaceAllString(tok, ""))
	}
	if h, ok := strings.CutPrefix(strings.ToLower(tok), "0x"); ok && isHex(h) {
		if len(h) <= 4 {
			return tok
		}
		return tok[:2] + a.hex(tok[2:])
	}
	return a.identifier(tok)
}

func isHex(s string) bool { return s != "" && !notHexRe.MatchString(s) }

var (
	charClassRe    = regexp.MustCompile(`\[(?:[^\]\\]|\\.)*\]`)
	charRangeRe    = regexp.MustCompile(`[\p{L}\p{N}]{4,}`)
	regexpEscapeRe = regexp.MustCompile(`\\[bBdDsSwWnrtfv]`)
)

func (a *Anonymizer) jsRegexp(s string) string {
	keep := func(s string) (string, bool) { return s, true }
	return a.withoutSecrets(s, func(s string) string {
		return a.scan(s, func(s string) string {
			return split(s, charClassRe, func(s string) (string, bool) {
				// Short runs are ranges, as in [a-fA-F0-9].
				return split(s, charRangeRe, func(w string) (string, bool) { return a.identifier(w), true }, func(s string) string { return s }), true
			}, func(s string) string {
				return split(s, regexpEscapeRe, keep, a.identifier)
			})
		})
	})
}

var escapeRe = regexp.MustCompile(`\\(?:x[0-9a-fA-F]{2}|u[0-9a-fA-F]{4}|u\{[0-9a-fA-F]+\}|[0-7]{1,3}|(?s:.))`)

// unquote returns the value of a string literal.
func unquote(tok string) string {
	v := tok[1:]
	if len(v) > 0 && v[len(v)-1] == tok[0] {
		v = v[:len(v)-1]
	}
	return escapeRe.ReplaceAllStringFunc(v, func(e string) string {
		switch c := e[1]; {
		case c == 'x' && len(e) == 4, c == 'u' && len(e) > 2:
			return string(rune(parseHex(strings.Trim(e[2:], "{}"))))
		case c >= '0' && c <= '7':
			n := 0
			for _, d := range e[1:] {
				n = n*8 + int(d-'0')
			}
			return string(rune(n))
		case c == 'n':
			return "\n"
		case c == 'r':
			return "\r"
		case c == 't':
			return "\t"
		case c == '\n':
			return ""
		}
		return e[1:]
	})
}
