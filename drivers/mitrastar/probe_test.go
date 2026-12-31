package mitrastar

import (
	"net/url"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

// result is the page with the output of a test, as JavaScript.
func result(out string) string {
	return `<script>var strings = "This area is read only."; var PingFlag = "0";
	var catFile = "` + out + `";</script>`
}

const oldPing = `PING 192.0.2.9 (192.0.2.9): 56 data bytes\n1 packets transmitted, 1 packets received, 0% packet loss\n`

func newProbe(t *testing.T, outputs ...string) (*fakePanel, *router.Router) {
	f := newFakePanel(t)
	path := "/cgi-bin/" + probeResultPage
	f.pages[path] = result(oldPing)
	f.onPost = func(string, url.Values) string {
		f.next = map[string][]string{path: nil}
		for _, o := range outputs {
			f.next[path] = append(f.next[path], result(o))
		}
		return ""
	}
	return f, f.open(t)
}

func TestPing(t *testing.T) {
	f, r := newProbe(t,
		oldPing, // not started yet
		`PING example.com (192.0.2.1): 56 data bytes\n64 bytes from`,
		`PING example.com (192.0.2.1): 56 data bytes\n64 bytes from 192.0.2.1: seq=0 &lt;ok&gt; \"q\"\n1 packets transmitted, 1 packets received, 0% packet loss\nround-trip min/avg/max = 1/1/1 ms`,
	)
	var got []string
	if err := router.Run(t.Context(), r.System.Ping, router.Probe{Host: "example.com"}, func(s string) { got = append(got, s) }); err != nil {
		t.Fatal(err)
	}
	equal(t, got, []string{
		"PING example.com (192.0.2.1): 56 data bytes",
		`64 bytes from 192.0.2.1: seq=0 <ok> "q"`,
		"1 packets transmitted, 1 packets received, 0% packet loss",
		"round-trip min/avg/max = 1/1/1 ms",
	})
	wantPosts(t, f, "/cgi-bin/mhs_diagnose.cgi?PINGFlag=1&diagAddr=example.com&sessionKey=&wanPVCFlag=0")
}

func TestOldResultIsNotShown(t *testing.T) {
	_, r := newProbe(t)
	err := router.Run(t.Context(), r.System.Ping, router.Probe{Host: "example.com"}, func(s string) { t.Errorf("showed %q", s) })
	if err == nil || !strings.Contains(err.Error(), "no new result") {
		t.Errorf("got %v", err)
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
		f, r := newProbe(t, `done\n`)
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
		f.pages[path] = result("")
		f.onPost = func(string, url.Values) string { f.pages[path] = result(`done\n`); return "" }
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
