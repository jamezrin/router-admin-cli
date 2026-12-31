package mitrastar

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

// result is the page with the output of a test: a script for each line, and a
// last one with the flag of the test unless it is empty.
func result(flag string, lines ...string) string {
	script := func(flag, line string) string {
		return fmt.Sprintf("<script>\n\tvar strings = \"\";\n\tvar PingFlag = \"%s\";\n\n\tvar catFile = \"%s\";\n</script>\n", flag, line)
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(script("", l))
	}
	if flag != "" {
		b.WriteString(script(flag, ""))
	}
	return b.String()
}

// idle is the page once it was read, or before a test starts.
var idle = result("0")

func newProbe(t *testing.T, outputs ...string) (*fakePanel, *router.Router) {
	f := newFakePanel(t)
	path := "/cgi-bin/" + probeResultPage
	f.pages[path] = idle
	f.onPost = func(string, url.Values) string {
		f.next = map[string][]string{path: append(outputs, idle)}
		return ""
	}
	return f, f.open(t)
}

func TestPing(t *testing.T) {
	long := strings.Repeat("x", maxProbePiece)
	f, r := newProbe(t,
		idle, // not started yet
		result("1", "PING example.com (192.0.2.1): 56 data bytes", "64 bytes from 192.0.2.1: seq=0 &lt;ok&gt;", long, "cut", "",
			"--- example.com ping statistics ---", "1 packets transmitted, 1 packets received, 0% packet loss"),
	)
	var got []string
	if err := router.Run(t.Context(), r.System.Ping, router.Probe{Host: "example.com"}, func(s string) { got = append(got, s) }); err != nil {
		t.Fatal(err)
	}
	equal(t, got, []string{
		"PING example.com (192.0.2.1): 56 data bytes",
		"64 bytes from 192.0.2.1: seq=0 <ok>",
		long + "cut",
		"",
		"--- example.com ping statistics ---",
		"1 packets transmitted, 1 packets received, 0% packet loss",
	})
	wantPosts(t, f, "/cgi-bin/mhs_diagnose.cgi?PINGFlag=1&diagAddr=example.com&sessionKey=&wanPVCFlag=0")
}

func TestProbeFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		outputs []string
		want    string
	}{
		"never starts": {nil, "no result"},
		"no output":    {[]string{result("1")}, "no route"},
		"another test": {[]string{result("1", "PING 192.0.2.9 (192.0.2.9): 56 data bytes")}, "another test"},
		"cut short":    {[]string{result("", "PING example.com (192.0.2.1): 56 data bytes")}, "cut short"},
	} {
		_, r := newProbe(t, tc.outputs...)
		err := router.Run(t.Context(), r.System.Ping, router.Probe{Host: "example.com"}, func(string) {})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestProbeFlags(t *testing.T) {
	for _, tc := range []struct {
		trace bool
		in    router.Probe
		flag  string
	}{
		{false, router.Probe{Host: "192.0.2.1"}, "1"},
		{false, router.Probe{Host: "2001:db8::1"}, "2"},
		{false, router.Probe{Host: "example.com", IPv6: true}, "2"},
		{true, router.Probe{Host: "192.0.2.1"}, "4"},
		{true, router.Probe{Host: "2001:db8::1"}, "3"},
	} {
		f, r := newProbe(t, result(tc.flag, "to "+tc.in.Host))
		a := r.System.Ping
		if tc.trace {
			a = r.System.Traceroute
		}
		if err := router.Run(t.Context(), a, tc.in, func(string) {}); err != nil {
			t.Error(err)
		}
		if len(f.posts) != 1 || !strings.Contains(f.posts[0], "PINGFlag="+tc.flag+"&") {
			t.Errorf("%+v: sent %v, want the flag %s", tc, f.posts, tc.flag)
		}
	}
}

func TestProbeRefuses(t *testing.T) {
	prepare := func(f *fakePanel) {
		path := "/cgi-bin/" + probeResultPage
		f.pages[path] = idle
		f.onPost = func(string, url.Values) string { f.pages[path] = result("1", "to example.com"); return "" }
	}
	refused := map[string]drivertest.RefusedInput[router.Probe]{
		"long name":       {In: router.Probe{Host: strings.Repeat("a", 40) + ".example.com"}, Want: "50"},
		"IPv4 as IPv6":    {In: router.Probe{Host: "192.0.2.1", IPv6: true}, Want: "IPv6"},
		"shell command":   {In: router.Probe{Host: "192.0.2.1;reboot"}, Want: "not an IP address"},
		"option":          {In: router.Probe{Host: "-f"}, Want: "not an IP address"},
		"address in zone": {In: router.Probe{Host: "fe80::1%$(reboot)"}, Want: "not an IP address"},
	}
	drivertest.RunAction(t, panelSuite(prepare), func(r *router.Router) router.Action[router.Probe, string] { return r.System.Ping },
		drivertest.Inputs[router.Probe]{Valid: map[string]router.Probe{"host": {Host: "example.com"}}, Refused: refused})
}
