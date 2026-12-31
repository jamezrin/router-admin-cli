package anonymize

import (
	"fmt"
	"html"
	"math/rand/v2"
	"net/url"
	"slices"
	"strings"
	"testing"
	"unicode"
)

func clean(t *testing.T, page string) string {
	t.Helper()
	out, withheld := New().Pages(map[string]string{"p": page})
	if len(withheld) > 0 {
		t.Fatalf("withheld: %s", page)
	}
	return out["p"]
}

// planted are made-up values that look like personal data.
var planted = map[string]string{
	"name":         "Zorbanek",
	"accented":     "Müñozek",
	"full name":    "Qwilliam Zorbanek",
	"ssid":         "Kwyjibo_5G",
	"operator":     "MOVISTAR_7F3A",
	"password":     "hunter2Zx9q",
	"symbols":      `p4&s"w'0<rd>zq\x`,
	"serial":       "MSTC8F3A21B7",
	"long number":  "8412345678901",
	"hex":          "9f86d081884c7d659a2feaa0c5",
	"mac":          "a4:3e:51:9c:0b:d7",
	"dashed mac":   "A4-3E-51-9C-0B-D7",
	"dotted mac":   "a43e.519c.0bd7",
	"bare mac":     "a43e519c0bd7",
	"public ip":    "81.47.193.206",
	"private ip":   "10.87.65.143",
	"ipv6":         "2a02:9130:84c7:1d2e:a63e:51ff:fe9c:bd7",
	"ipv6 prefix":  "2a02:9130:84c7:1d2e",
	"email":        "zorbanek@kwyjibo.example",
	"phone":        "+34 612 847 395",
	"plain phone":  "612847395",
	"sip":          "sip:612847395@ims.kwyjibo.example",
	"non-latin":    "Зорбанек",
	"token":        "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ6b3Ii",
	"host":         "nas.zorbanek.example",
	"uuid":         "3f2b8c1e-7d4a-4e6f-9b0a-5c8d7e6f1a2b",
	"date of name": "zorbanek1987",
}

// positions are places where a panel may show a value.
var positions = []string{
	`%s`,
	`<td>%s</td>`,
	`<td class="table_font">1</td><td>%s - <span>192.168.1.5</span></td>`,
	`<p>Connected to %s since 3 days</p>`,
	`<title>%s</title>`,
	`<textarea name="log">%s</textarea>`,
	`<textarea>line one`,
	`<option value="1" selected>%s`,
	`<input type="text" name="x" value="%s">`,
	`<input type=hidden name=ssid value=%s>`,
	`<input type='password' value='%s'/>`,
	`<INPUT TYPE="TEXT" NAME="hostName" VALUE="%s">`,
	`<div id="%s" class="row_%s" name="dev-%s">`,
	`<a href="/cgi-bin/edit.cgi?name=%s&x=1">Edit</a>`,
	`<a href="javascript:edit('%s', 1)">Edit</a>`,
	`<img src="map.png" alt="%s" title="%s" onclick="show('%s',0);">`,
	`<div data-device="%s" %s>`,
	`<%s>`,
	`<!-- %s -->`,
	`<!-- <td>%s</td> -->`,
	`<!-- never closed %s`,
	`<!DOCTYPE %s>`,
	`<noscript><b>%s</b></noscript>`,
	`<iframe><td>%s</td></iframe>`,
	`<input name="x" value="%s`,
	`<style>.a { content: "%s"; } /* %s */</style>`,
	`<div style="background: url(%s)">`,
	`<script>var a = "%s";</script>`,
	`<script>var a = '%s'</script>`,
	"<script>var a = `%s`</script>",
	`<script>var list = new Array("one", "%s", "two");</script>`,
	`<script>var o = {name: "%s", "ssid": '%s'};</script>`,
	`<script>var o = {"%s": 1};</script>`,
	`<script>// %s` + "\n" + `var a = 1;</script>`,
	`<script>/* %s */</script>`,
	`<script>/* %s</script>`,
	`<script>x = "<td id='a'>%s</td>";</script>`,
	`<script>x = "<input name='key' value='%s'>";</script>`,
	`<script>x = "<input value='" + "%s" + "'>";</script>`,
	`<script>$("#ssid").val("%s"); f('a', '%s');</script>`,
	`<script>x = a / 2; y = "%s" / 3;</script>`,
	`<script>if (/%s/.test(x)) { y = 1; }</script>`,
	`<script>x = "unclosed %s` + "\n" + `y = 1;</script>`,
	`<script>location = "/cgi-bin/a.cgi?psk=%s&b=2";</script>`,
	`<script>x = "a,%s;b|%s:c";</script>`,
	`<script type="text/x-jquery-tmpl"><td>%s</td></script>`,
	`{"devices": [{"name": "%s"}, "%s"]}`,
	`[["1", "%s"], ["2", '%s']]`,
	`<sCrIpT>var a = "%s"</ScRiPt><TD>%s</TD>`,
}

func escapeAll(format string) func(string) string {
	return func(s string) string {
		var b strings.Builder
		for _, r := range s {
			fmt.Fprintf(&b, format, r)
		}
		return b.String()
	}
}

func alternate(s string) string {
	r := []rune(s)
	for i := range r {
		if i%2 == 0 {
			r[i] = unicode.ToUpper(r[i])
		} else {
			r[i] = unicode.ToLower(r[i])
		}
	}
	return string(r)
}

func percentAll(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// encodings are ways to write a value. Any may appear anywhere, even where a
// browser would not decode it.
var encodings = map[string]func(string) string{
	"plain":            func(s string) string { return s },
	"upper":            strings.ToUpper,
	"lower":            strings.ToLower,
	"alternate":        alternate,
	"entities":         html.EscapeString,
	"decimal entities": escapeAll("&#%d;"),
	"hex entities":     escapeAll("&#x%x;"),
	"query":            url.QueryEscape,
	"path":             url.PathEscape,
	"percent":          percentAll,
	"double percent":   func(s string) string { return url.QueryEscape(percentAll(s)) },
	"js unicode":       escapeAll(`\u%04x`),
	"js escape":        escapeAll(`%%u%04X`),
	"entity percent":   func(s string) string { return escapeAll("&#%d;")(url.QueryEscape(s)) },
	"backslashes":      func(s string) string { return strings.NewReplacer(`"`, `\"`, `'`, `\'`, `\`, `\\`).Replace(s) },
}

// canonical removes case and separators, which do not hide a value.
func canonical(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// survives reports whether secret can be found in out, however it is encoded.
func survives(out, secret string) bool {
	want := canonical(secret)
	seen := map[string]bool{}
	var look func(s string, depth int) bool
	look = func(s string, depth int) bool {
		if depth > 4 || seen[s] {
			return false
		}
		seen[s] = true
		return strings.Contains(canonical(s), want) ||
			look(html.UnescapeString(s), depth+1) || look(unpercent(s), depth+1) || look(unquote(`"`+s+`"`), depth+1)
	}
	return look(out, 0)
}

func TestNothingPlantedSurvives(t *testing.T) {
	for kind, secret := range planted {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			for enc, encode := range encodings {
				for _, pos := range positions {
					page := strings.ReplaceAll(pos, "%s", encode(secret))
					if out := clean(t, page); survives(out, secret) {
						t.Errorf("%s survives:\n in  %s\n out %s", enc, page, out)
					}
				}
			}
		})
	}
}

// Values can also break the page they are in, as panels often fail to escape
// them.
func TestNothingSurvivesInBrokenPages(t *testing.T) {
	noise := []string{`"`, `'`, "`", `<`, `>`, `</script>`, `<script>`, `<!--`, `-->`, `/*`, `*/`, `//`, `/`, `\`, "\n", ` `,
		`=`, `(`, `)`, `{`, `}`, `;`, `,`, `:`, `&`, `&#`, `%`, `%2`, `value=`, `<input `, `<td>`, `var ssid = `, `return `, `<style>`, `<textarea>`, `x`, `é`}
	secrets := []string{"Zorbanek", "hunter2Zx9q", "a4:3e:51:9c:0b:d7", "zorbanek@kwyjibo.example", "8412345678901", "9f86d081884c7d659a2feaa0c5"}
	for i, secret := range secrets {
		t.Run(secret, func(t *testing.T) {
			t.Parallel()
			rnd := rand.New(rand.NewPCG(1, uint64(i)))
			for range 3000 {
				var b strings.Builder
				for i := range 12 {
					if i == 4 || i == 8 {
						b.WriteString(" " + secret + " ")
					}
					b.WriteString(noise[rnd.IntN(len(noise))])
				}
				out, _ := New().Pages(map[string]string{"p": b.String()})
				if survives(out["p"], secret) {
					t.Fatalf("survives:\n in  %q\n out %q", b.String(), out["p"])
				}
			}
		})
	}
}

func FuzzPages(f *testing.F) {
	for _, p := range positions {
		before, after, _ := strings.Cut(p, "%s")
		f.Add(before, after)
	}
	f.Fuzz(func(t *testing.T, before, after string) {
		out, _ := New().Pages(map[string]string{"p": before + " Zorbanek " + after})
		if survives(out["p"], "Zorbanek") {
			t.Errorf("survives in %q", out["p"])
		}
	})
}

// Harmless words are replaced where a panel is known to keep a secret, and
// everywhere else it appears.
func TestSecretsMadeOfKnownWords(t *testing.T) {
	for _, field := range []string{
		`<input type="text" name="ssid_1" value="my home network">`,
		`<input type="password" name="x" value="my home network">`,
		`<input id="WPAPSK_Key" value="my home network">`,
		`<textarea name="passphrase">my home network</textarea>`,
		`<div data-psk="my home network">`,
		`<a href="x.cgi?ssid=my%20home%20network">`,
		`<script>var wpaKey = "my home network";</script>`,
		`<script>var userNames = new Array("", "my home network");</script>`,
		`<script>x = {ssid: "my home network"};</script>`,
		`<script>x = {"ssid": "my home network"};</script>`,
		`<script>document.form.ssid.value = "my home network";</script>`,
		`<script>document.getElementById("ssid").value = 'my home network';</script>`,
		`<script>$("#ssid").val("my home network");</script>`,
		`{"ssid": "my home network"}`,
	} {
		a := New()
		out, _ := a.Pages(map[string]string{
			"1": `<td>MY Home network</td><p>Joined my home network again</p><script>/* my home network */ f("my home network!")</script>`,
			"2": field,
		})
		for name, page := range out {
			if survives(page, "my home network") {
				t.Errorf("%s: page %s: %s", field, name, page)
			}
		}
	}
	// A short number is harmless, unless it is a PIN.
	for _, page := range []string{`<input name="pin" value="4821">`, `<script>var userPin_ = 1, pinCode = 4821;</script>`, `<script>var pin = "4821"</script>`} {
		if out := clean(t, page); strings.Contains(out, "4821") {
			t.Error(out)
		}
	}
}

// A cell whose id says that it holds a secret is not a label if it has digits.
func TestCellsWithSensitiveIDs(t *testing.T) {
	page := `<td id="Serial_Text">Serial number</td><td id="Serial_Value">SERIAL123</td><td id="WPSPin_Value">4821</td>`
	want := `<td id="Serial_Text">Serial number</td><td id="Serial_Value">sample1</td><td id="WPSPin_Value">sample2</td>`
	if out := clean(t, page); out != want {
		t.Errorf("got %s", out)
	}
}

func TestGivenSecret(t *testing.T) {
	a := New("internet")
	out, _ := a.Pages(map[string]string{"p": `<td>Internet</td><td>Status</td>`})
	if want := `<td>sample1</td><td>Status</td>`; out["p"] != want {
		t.Errorf("got %s", out["p"])
	}
}

func TestSplitAddresses(t *testing.T) {
	out := clean(t, `<input name=ip1 value=81><input name=ip2 value=47>.<input name="ip3" value="193"><input name=ip4 value=206>
		<input name="mac0" value="A4"><input name="mac1" value="3E"><input name="mac2" value="51"><input name="mac3" value="9C"><input name="mac4" value="0B"><input name="mac5" value="D7">
		<input name="mask1" value="255"><input name="mask2" value="255"><input name="mask3" value="255"><input name="mask4" value="0">`)
	want := `<input name=ip1 value="203"><input name=ip2 value="0">.<input name="ip3" value="113"><input name=ip4 value="1">
		<input name="mac0" value="02"><input name="mac1" value="00"><input name="mac2" value="00"><input name="mac3" value="00"><input name="mac4" value="00"><input name="mac5" value="01">
		<input name="mask1" value="255"><input name="mask2" value="255"><input name="mask3" value="255"><input name="mask4" value="0">`
	if out != want {
		t.Errorf("got %s", out)
	}
}

func TestFormats(t *testing.T) {
	for in, want := range map[string]string{
		// Kept.
		"255.255.255.0 0.0.0.255 0.0.0.0 127.0.0.1 239.255.255.250": "",
		"192.168.1.1 192.168.1.0/24 192.168.1.255":                  "",
		":: ::1 ff02::1 ff02::1:2":                                  "",
		"00:00:00:00:00:00 FF:FF:FF:FF:FF:FF":                       "",
		"31/12/2026 19:47:22, 2026-12-31 19:47, 8 days: 3 hours":    "",
		"1000M/Full, 5GHz, 802.11ac, -16.50 dBm, 65535, 300000":     "",
		// Consistent, and in the same format.
		"a4:3e:51:9c:0b:d7 A4-3E-51-9C-0B-D7 a43e519c0bd7 A43E.519C.0BD7 a4:3e:51:9c:0b:d8": "02:00:00:00:00:01 02-00-00-00-00-01 020000000001 0200.0000.0001 02:00:00:00:00:02",
		"192.168.1.77 192.168.1.33 192.168.1.77":                                            "192.168.1.2 192.168.1.3 192.168.1.2",
		"10.9.8.0/24 10.9.8.1 10.9.8.7 10.9.7.7 10.9.8.255 172.20.3.4 192.168.77.4":         "10.0.1.0/24 10.0.1.1 10.0.1.2 10.0.2.2 10.0.1.255 172.16.1.2 192.168.2.2",
		"81.47.193.206 81.47.193.207 81.47.193.206":                                         "203.0.113.1 203.0.113.2 203.0.113.1",
		"2a02:9130:84c7:1d2e::1 2A02:9130:84C7:1D2E::/64 2a02:9130:84c7:1d2f::1":            "2001:db8:0:1::1 2001:db8:0:1::/64 2001:db8:0:2::1",
		"fe80::a63e:51ff:fe9c:bd7 fd12:3456:789a:1::5 ::ffff:81.47.193.206":                 "fe80::1 fd00:0:0:1::1 ::ffff:203.0.113.1",
		"612847395, 8412345678901":                                                          "100000001, 1000000000001",
		"9F86D081884C7D65, 9f86d081884c7d65":                                                "0000000000000001, 0000000000000001",
	} {
		if want == "" {
			want = in
		}
		if got := clean(t, "<td>"+in+"</td>"); got != "<td>"+want+"</td>" {
			t.Errorf("%s\ngot  %s\nwant %s", in, got, want)
		}
	}
}

// Drivers are written from the anonymised pages, so their code and structure
// must stay the same.
func TestHarmlessPageIsUnchanged(t *testing.T) {
	page := `<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Transitional//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-transitional.dtd">
<html xmlns="http://www.w3.org/1999/xhtml"><head>
<meta http-equiv="Content-Type" content="text/html; charset=iso-8859-1">
<link rel=stylesheet href="/html/mhs/css/style.css" type="text/css">
<style>.main { color: #cc9999; width: 100%; } #menu, td.top_font { margin: 0 5px; }</style>
<script src="/html/mhs/js/jquery-3.6.3.min.js"></script>
<script>
// check the form before sending it
var maxLength = 32, re = /^[0-9a-fA-F]{12}$/;
function doSubmit(form) {
	if (!re.test(form.wlanKey.value) || form.ssid.value == '') { alert("Password is invalid"); return false; }
	$("#ssid").attr("disabled", true); var x = a / 2 + b[1] / 3;
	document.getElementById("wlStatus").innerHTML = "<b class='on'>Activado</b>";
	var securityMode = "WPA2PSK", keyType = 'wep';
	window.location = "/cgi-bin/portForwarding.cgi?index=" + i + "&edit=1";
}
</script></head>
<body bgcolor=#ffffff onload="doSubmit(document.forms[0])">
<table width="100%"><tr><td id="MLG_WLAN5G_RSSI">MAC Address:&nbsp;</td><td>Informaci&oacute;n del dispositivo</td></tr></table>
<input type="submit" name="Submit" value="Apply" disabled><input type=radio name=dhcp value=1 checked>
<!-- <td>disabled</td> --></body></html>`
	if got := clean(t, page); got != page {
		g, w := strings.Split(got, "\n"), strings.Split(page, "\n")
		for i := range min(len(g), len(w)) {
			if g[i] != w[i] {
				t.Errorf("line %d\ngot  %s\nwant %s", i+1, g[i], w[i])
			}
		}
	}
}

func TestConsistentAcrossPages(t *testing.T) {
	out, _ := New().Pages(map[string]string{
		"a": `<script>f('Zorbanek PC', '10.1.2.3');</script>`,
		"b": `<span>zorbanek pc - <b>10.1.2.3</b></span>`,
	})
	if out["a"] != `<script>f('sample1', '10.0.1.2');</script>` || out["b"] != `<span>sample1 - <b>10.0.1.2</b></span>` {
		t.Errorf("got %q", out)
	}
}

func TestSummary(t *testing.T) {
	a := New("routerpass")
	a.Pages(map[string]string{
		"a": `<td>Kwyjibo</td><td>Zorbanek</td><td>a4:3e:51:9c:0b:d7</td><td>A4-3E-51-9C-0B-D7</td>`,
		"b": `<input name=ssid value=Kwyjibo>`,
	})
	want := []Count{{MAC, 1}, {Secret, 1}, {SSID, 1}, {Text, 1}}
	if got := a.Summary(); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestLeakIsWithheld(t *testing.T) {
	a := New("Kwyjibo-net")
	a.compileSecrets()
	a.words("a4:3e:51:9c:0b:d7")
	for page, want := range map[string]bool{
		"nothing":                     false,
		"x KWYJIBO-net":               true,
		"Kwyjibo%2Dnet":               true,
		"Kwyjibo&#45;net":             true,
		"MAC A43E519C0BD7":            true,
		`<b title="a4-3e-51-9c-0b-d7`: true,
	} {
		if a.leaks(page) != want {
			t.Errorf("%s: want %v", page, want)
		}
	}
}

func TestSimpleSecretInsideReplacements(t *testing.T) {
	a := New()
	clean, withheld := a.Pages(map[string]string{
		"pin":    `<input name="PIN" value="00000000">`,
		"status": `<td>AC:12:03:04:05:06</td><td>AC1203040506</td>`,
	})
	if len(withheld) != 0 || !strings.Contains(clean["status"], "020000000001") {
		t.Errorf("withheld %v, got %v", withheld, clean)
	}
	if strings.Contains(clean["pin"], "00000000") {
		t.Errorf("kept the PIN: %s", clean["pin"])
	}
}
