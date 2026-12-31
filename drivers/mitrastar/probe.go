package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"html"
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
	probeAttempts   = 5
	// maxProbePiece is the length at which the router cuts a line in two.
	maxProbePiece = 126
)

// probeKind is a test that the router can run.
type probeKind struct{ flag4, flag6 string }

var (
	ping       = probeKind{flag4: "1", flag6: "2"}
	traceroute = probeKind{flag4: "4", flag6: "3"}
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

// Run starts a test and reads its output, which the router gives only once and
// sends as the test goes on.
func (p probe) Run(ctx context.Context, in router.Probe, emit func(string)) error {
	flag := p.kind.flag4
	if a, err := netip.ParseAddr(in.Host); in.IPv6 || (err == nil && a.Is6()) {
		flag = p.kind.flag6
	}
	err := p.post(ctx, "/cgi-bin/"+probePage, url.Values{
		"wanPVCFlag": {"0"},
		"diagAddr":   {in.Host},
		"PINGFlag":   {flag},
		"sessionKey": {""},
	})
	if err != nil {
		return err
	}
	for range probeAttempts {
		o := probeOutput{host: in.Host, flag: flag, emit: emit}
		if err := p.session.lines(ctx, "/cgi-bin/"+probeResultPage, o.add); err != nil {
			return err
		}
		if o.ended || o.shown {
			return o.end()
		}
		// It has not started yet.
		if err := wait.Sleep(ctx, probeInterval); err != nil {
			return err
		}
	}
	return errNoProbe
}

var (
	errNoProbe   = errors.New("the router gave no result")
	probePieceRe = regexp.MustCompile(`^\s*var catFile = "(.*)";\s*$`)
	probeFlagRe  = regexp.MustCompile(`^\s*var PingFlag = "(\d*)";\s*$`)
)

// probeOutput takes the output of a test out of the result page. It has a
// script for each line of the output, and a last one with the flag of the test.
type probeOutput struct {
	host, flag string
	emit       func(string)
	line       string // so far
	shown      bool
	ended      bool
}

func (o *probeOutput) add(page string) error {
	if m := probeFlagRe.FindStringSubmatch(page); m != nil {
		o.ended = o.ended || m[1] == o.flag
		return nil
	}
	m := probePieceRe.FindStringSubmatch(page)
	if m == nil || (o.ended && m[1] == "") {
		return nil
	}
	o.line += html.UnescapeString(m[1])
	if len(m[1]) >= maxProbePiece {
		return nil
	}
	return o.show()
}

// show gives the line that was read. The first one names the host.
func (o *probeOutput) show() error {
	line := strings.TrimRight(o.line, " \r")
	o.line = ""
	if !o.shown {
		if line == "" {
			return nil
		}
		if !strings.Contains(strings.ToLower(line), strings.ToLower(o.host)) {
			return errors.New("the router answered with the result of another test; try again")
		}
	}
	o.shown = true
	o.emit(line)
	return nil
}

func (o *probeOutput) end() error {
	if o.line != "" {
		if err := o.show(); err != nil {
			return err
		}
	}
	switch {
	case !o.shown:
		return fmt.Errorf("%w; it may have no route to the host", errNoProbe)
	case !o.ended:
		return errors.New("the test was cut short")
	}
	return nil
}
