package anonymize

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// attr is an attribute of a tag, given by the position of its parts.
type attr struct {
	name                 string // in lower case
	nameStart, nameEnd   int
	valueStart, valueEnd int // equal if it has no value
	quoted               bool
}

// parseTag finds the attributes of a tag as browsers do. The tokenizer decodes
// them, which would not allow keeping the original markup.
func parseTag(raw string) (nameEnd int, attrs []attr) {
	const space = " \t\r\n\f"
	i := 1
	skip := func(chars string) {
		for i < len(raw) && strings.IndexByte(chars, raw[i]) >= 0 {
			i++
		}
	}
	until := func(chars string) {
		for i < len(raw) && strings.IndexByte(chars, raw[i]) < 0 {
			i++
		}
	}
	skip("/")
	until(space + "/>")
	nameEnd = i
	for {
		skip(space + "/")
		if i >= len(raw) || raw[i] == '>' {
			return nameEnd, attrs
		}
		at := attr{nameStart: i}
		i++ // a name may start with "="
		until(space + "/>=")
		at.nameEnd = i
		at.name = strings.ToLower(raw[at.nameStart:i])
		skip(space)
		if i < len(raw) && raw[i] == '=' {
			i++
			skip(space)
			if i < len(raw) && (raw[i] == '"' || raw[i] == '\'') {
				quote := raw[i : i+1]
				i++
				at.quoted, at.valueStart = true, i
				until(quote)
				at.valueEnd = i
				i = min(i+1, len(raw))
			} else {
				at.valueStart = i
				until(space + ">")
				at.valueEnd = i
			}
		}
		attrs = append(attrs, at)
	}
}

type tag struct {
	raw   string
	name  string
	end   int // of the name
	attrs []attr
}

func newTag(raw string) *tag {
	t := &tag{raw: raw}
	t.end, t.attrs = parseTag(raw)
	t.name = strings.ToLower(strings.TrimLeft(raw[:t.end], "</"))
	return t
}

func (t *tag) attr(name string) string {
	for _, at := range t.attrs {
		if at.name == name {
			return html.UnescapeString(t.raw[at.valueStart:at.valueEnd])
		}
	}
	return ""
}

// rewrite returns the tag with its names and values replaced.
func (t *tag) rewrite(name func(string) string, value func(at attr, v string) string) string {
	var b strings.Builder
	b.WriteString(name(t.raw[:t.end]))
	last := t.end
	for _, at := range t.attrs {
		b.WriteString(t.raw[last:at.nameStart])
		if n := t.raw[at.nameStart:at.nameEnd]; hasLetter(n) || noText(n) {
			b.WriteString(name(n))
		} else {
			// Not a name, but part of an unquoted value with spaces.
			b.WriteString("unnamed")
		}
		last = at.nameEnd
		if at.valueStart == at.valueEnd {
			continue
		}
		b.WriteString(t.raw[last:at.valueStart])
		raw := t.raw[at.valueStart:at.valueEnd]
		old := html.UnescapeString(raw)
		switch v := value(at, old); {
		case v == old:
			b.WriteString(raw)
		case at.quoted:
			quote := t.raw[at.valueStart-1 : at.valueStart]
			b.WriteString(strings.ReplaceAll(textEscaper.Replace(v), quote, html.EscapeString(quote)))
		default:
			b.WriteString(`"` + html.EscapeString(v) + `"`)
		}
		last = at.valueEnd
	}
	b.WriteString(t.raw[last:])
	return b.String()
}

func hasLetter(s string) bool { return strings.IndexFunc(s, unicode.IsLetter) >= 0 }

var textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

var templateRe = regexp.MustCompile(`(?i)tmpl|template|html`)

func (a *Anonymizer) html(s string) string { return a.nested(s, a.markup) }

func (a *Anonymizer) markup(s string) string {
	split := a.splitAddresses(s)
	var (
		b    strings.Builder
		open = &tag{} // the last tag
		z    = html.NewTokenizer(strings.NewReader(s))
		read int
	)
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			// What is left is an unfinished tag, or text around one.
			b.WriteString(a.withoutSecrets(s[read:], a.words))
			return b.String()
		}
		raw := string(z.Raw())
		start := read
		read += len(raw)
		switch tt {
		case html.TextToken:
			b.WriteString(a.content(open, raw))
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			open = newTag(raw)
			b.WriteString(open.rewrite(a.identifier, func(at attr, v string) string {
				if r, ok := split[start]; ok && at.name == "value" {
					return r
				}
				return a.attribute(open, at.name, v)
			}))
			if tt == html.EndTagToken {
				open = &tag{}
			}
		case html.CommentToken:
			// Comments often hold disabled markup.
			inner, ok := strings.CutPrefix(raw, "<!--")
			if !ok {
				b.WriteString(a.withoutSecrets(raw, a.words))
				break
			}
			inner, closed := strings.CutSuffix(inner, "-->")
			b.WriteString("<!--" + a.html(inner))
			if closed {
				b.WriteString("-->")
			}
		default:
			b.WriteString(a.withoutSecrets(raw, a.words))
		}
	}
}

// content anonymises the text that follows the tag open.
func (a *Anonymizer) content(open *tag, s string) string {
	switch open.name {
	case "script":
		if templateRe.MatchString(open.attr("type")) {
			return a.html(s)
		}
		return a.js(s)
	case "style":
		return a.css(s)
	case "textarea":
		return a.formValue(open, s)
	case "iframe", "noembed", "noframes", "noscript", "xmp":
		return a.html(s)
	}
	// Labels have such ids too, but no numbers.
	if k, ok := sensitive(open.attr("id")); ok && threeDigitsRe.MatchString(s) && !setting(s) {
		return a.secretOrAddress(s, k)
	}
	return a.value(s)
}

var threeDigitsRe = regexp.MustCompile(`\d{3}`)

func (a *Anonymizer) attribute(t *tag, name, v string) string {
	scheme, code, _ := strings.Cut(v, ":")
	switch {
	case strings.EqualFold(strings.TrimSpace(scheme), "javascript"):
		return scheme + ":" + a.js(code)
	case strings.HasPrefix(name, "on"):
		return a.js(v)
	case name == "id" || name == "name" || name == "class" || name == "for" || name == "type":
		return a.identifier(v)
	case name == "style":
		return a.css(v)
	case name == "value" && t.name == "input":
		return a.formValue(t, v)
	case name == "value" || name == "href" || name == "src" || name == "action" || name == "content":
		return a.value(v)
	}
	// "key" by itself is how panels look up translations.
	if k, ok := sensitive(name); ok && name != "key" && !setting(v) {
		return a.secretOrAddress(v, k)
	}
	return a.value(v)
}

func (a *Anonymizer) formValue(field *tag, v string) string {
	switch strings.ToLower(field.attr("type")) {
	case "password":
		return a.secret(v, Secret)
	case "button", "submit", "reset", "radio", "checkbox", "image":
		return a.value(v)
	}
	for _, name := range []string{field.attr("name"), field.attr("id")} {
		if k, ok := sensitive(name); ok && !setting(v) {
			return a.secretOrAddress(v, k)
		}
	}
	return a.value(v)
}

var fieldNumberRe = regexp.MustCompile(`(?i)[0-9a-f]$`)

// splitAddresses finds IPv4 and MAC addresses that a form splits into one field
// per byte. It returns the new values by the position of their tag.
func (a *Anonymizer) splitAddresses(s string) map[int]string {
	type field struct {
		at          int
		stem, value string
	}
	var fields []field
	z := html.NewTokenizer(strings.NewReader(s))
	for read := 0; z.Next() != html.ErrorToken; {
		raw := string(z.Raw())
		if len(raw) > 6 && strings.EqualFold(raw[:6], "<input") {
			t := newTag(raw)
			switch strings.ToLower(t.attr("type")) {
			case "", "text", "hidden", "number", "tel":
				name := t.attr("name")
				if name == "" {
					name = t.attr("id")
				}
				if fieldNumberRe.MatchString(name) {
					fields = append(fields, field{read, name[:len(name)-1], strings.TrimSpace(t.attr("value"))})
				}
			}
		}
		read += len(raw)
	}
	out := map[int]string{}
	for i := 0; i < len(fields); {
		n := i + 1
		for n < len(fields) && fields[n].stem == fields[i].stem {
			n++
		}
		group := fields[i:n]
		i = n
		var values []string
		for _, f := range group {
			values = append(values, f.value)
		}
		var replaced []string
		switch {
		case len(group) == 4 && isBytes(values, 10):
			ip, _ := a.ipv4(strings.Join(values, "."))
			replaced = strings.Split(ip, ".")
		case len(group) == 6 && isBytes(values, 16):
			mac, _ := a.pairs(strings.Join(values, ":"))
			replaced = strings.Split(mac, ":")
		}
		for j, v := range replaced {
			out[group[j].at] = v
		}
	}
	return out
}

func isBytes(values []string, base int) bool {
	for _, v := range values {
		if _, err := strconv.ParseUint(v, base, 8); err != nil || base == 16 && len(v) > 2 {
			return false
		}
	}
	return true
}
