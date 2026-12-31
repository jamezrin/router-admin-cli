package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jamezrin/router-admin-cli/internal/wait"
	"github.com/jamezrin/router-admin-cli/router"
)

const (
	probePage       = "mhs_diagnose.cgi"
	probeResultPage = "mhs_diagGeneral.cgi"
	maxProbeHost    = 50 // the size of the field
	probeInterval   = time.Second
)

// probeKind is a test that the router can run.
type probeKind struct {
	flag4, flag6 string
	// end is in the output of a test that finished. Without it, the test is
	// over after quiet reads without news.
	end   string
	quiet int
}

var (
	ping = probeKind{flag4: "1", flag6: "2", end: "packet loss", quiet: 10}
	// Each hop that does not answer takes some 15 seconds.
	traceroute = probeKind{flag4: "4", flag6: "3", quiet: 20}
)

// probe implements router.Action.
type probe struct {
	writer
	kind probeKind
}

// Harmless implements router.Harmless.
func (probe) Harmless() {}

func (p probe) Check(_ context.Context, in router.Probe) error {
	if err := router.CheckHost(in.Host); err != nil {
		return err
	}
	if len(in.Host) > maxProbeHost {
		return fmt.Errorf("the router takes hosts of up to %d characters", maxProbeHost)
	}
	if a, err := netip.ParseAddr(in.Host); err == nil && a.Is4() && in.IPv6 {
		return fmt.Errorf("%s is not an IPv6 address", in.Host)
	}
	return nil
}

// Run starts a test and reads its output until it ends. The router keeps the
// output of the last test, so that of another one must not be shown.
func (p probe) Run(ctx context.Context, in router.Probe, emit func(string)) error {
	old, err := p.output(ctx)
	if err != nil {
		return err
	}
	flag := p.kind.flag4
	if a, err := netip.ParseAddr(in.Host); in.IPv6 || (err == nil && a.Is6()) {
		flag = p.kind.flag6
	}
	err = p.post(ctx, "/cgi-bin/"+probePage, url.Values{
		"wanPVCFlag": {"0"},
		"diagAddr":   {in.Host},
		"PINGFlag":   {flag},
		"sessionKey": {""},
	})
	// The router may answer only once the test ends.
	if err != nil && !errors.Is(err, router.ErrInterrupted) {
		return err
	}

	last, shown := old, 0
	for quiet := 0; quiet < p.kind.quiet; {
		if err := wait.Sleep(ctx, probeInterval); err != nil {
			return err
		}
		now, err := p.output(ctx)
		if busy(ctx, err) {
			continue
		}
		if err != nil {
			return err
		}
		if now == last {
			quiet++
			continue
		}
		last, quiet = now, 0
		// The last line may be incomplete.
		lines := strings.Split(now, "\n")
		lines = lines[:len(lines)-1]
		for ; shown < len(lines); shown++ {
			emit(lines[shown])
		}
		if p.kind.end != "" && strings.Contains(now, p.kind.end) {
			quiet = p.kind.quiet - 1 // one more read, for the lines after it
		}
	}
	if last == old {
		return errors.New("the router gave no new result; it may be unable to find the host")
	}
	lines := strings.Split(last, "\n")
	for _, l := range lines[min(shown, len(lines)):] {
		if l != "" {
			emit(l)
		}
	}
	return nil
}

// busy reports whether a page did not arrive in time, though there is still
// some left.
func busy(ctx context.Context, err error) bool {
	var n net.Error
	return errors.As(err, &n) && n.Timeout() && ctx.Err() == nil
}

var (
	probeOutputRe = regexp.MustCompile(`(?s)var catFile = "((?:[^"\\]|\\.)*)";`)
	jsEscapeRe    = regexp.MustCompile(`(?s)\\.`)
	lineBreakRe   = regexp.MustCompile(`(?i)<br\s*/?>|\r\n?`)
)

// output returns what the last test wrote. The page has it as a JavaScript
// string of HTML.
func (p probe) output(ctx context.Context) (string, error) {
	doc, err := p.page(ctx, probeResultPage)
	if err != nil {
		return "", err
	}
	s := jsEscapeRe.ReplaceAllStringFunc(doc.find(probeOutputRe, "test result"), func(e string) string {
		switch e[1] {
		case 'n':
			return "\n"
		case 'r':
			return ""
		case 't':
			return "\t"
		}
		return e[1:]
	})
	return html.UnescapeString(lineBreakRe.ReplaceAllString(s, "\n")), doc.err
}
