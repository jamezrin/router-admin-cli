package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

// advanced24 has the settings of the 2.4GHz radio that few people need.
type advanced24 struct {
	FragmentThreshold int    `json:"fragment-threshold" help:"longest frame in bytes, an even number from 256 to 2346"`
	Preamble          string `json:"preamble" help:"start of each frame" enum:"long,short"`
	DTIM              int    `json:"dtim" help:"beacons between wake-ups of sleeping devices, 1 to 10"`
	GuardInterval     string `json:"guard-interval" help:"pause between symbols" enum:"auto,long,short"`
	Coexistence       bool   `json:"coexistence" help:"use narrow channels if neighbours need it"`
	PMF               string `json:"pmf" help:"protection of management frames" enum:"disabled,optional,required"`
	UniqueSSID        bool   `json:"unique-ssid" help:"copy the name and key of the main 2.4GHz network to the 5GHz one"`
}

type advanced5 struct {
	DTIM            int    `json:"dtim" help:"beacons between wake-ups of sleeping devices, 1 to 10"`
	GuardInterval   string `json:"guard-interval" help:"pause between symbols" enum:"auto,long,short"`
	PMF             string `json:"pmf" help:"protection of management frames" enum:"disabled,optional,required"`
	Beamforming     bool   `json:"beamforming" help:"aim the signal at each device"`
	AirtimeFairness bool   `json:"airtime-fairness" help:"keep slow devices from slowing the others"`
	SCS             bool   `json:"scs" help:"change channel by itself if there is interference; needs an automatic channel"`
	SmartDFS        bool   `json:"smart-dfs" help:"pick well among the channels shared with radars; needs an automatic channel"`
	TDWR            bool   `json:"tdwr" help:"use the channels of weather radars"`
	Roaming         bool   `json:"roaming" help:"help devices move between access points"`
}

var guardIntervals = map[string]string{"0": "long", "1": "auto", "2": "short"}

// codeOf is the inverse of a table of names by code.
func codeOf(names map[string]string, name string) (string, bool) {
	for code, n := range names {
		if n == name {
			return code, true
		}
	}
	return "", false
}

// named returns the name of the code that a field of the form has.
func (o *othersPage) named(field string, names map[string]string) string {
	name, ok := names[o.form.Get(field)]
	if !ok {
		o.fail("unknown %s %q", field, o.form.Get(field))
	}
	return name
}

func (o *othersPage) number(field string) int { return o.atoi(field, o.form.Get(field)) }

func (o *othersPage) on(field string) bool {
	v := o.form.Get(field)
	return v == "1" || v == "true"
}

var preambles = map[string]string{"0": "long", "1": "short"}

func (o *othersPage) advanced24() advanced24 {
	return advanced24{
		FragmentThreshold: o.number("FragThreshold"),
		Preamble:          o.named("TxPreamble", preambles),
		DTIM:              o.number("DtimPeriod"),
		GuardInterval:     o.named("HT_GI", guardIntervals),
		Coexistence:       o.on("Coexistence"),
		PMF:               o.form.Get("Pmf"),
		UniqueSSID:        o.on("EnableUniqueSSID"),
	}
}

func (o *othersPage) advanced5() advanced5 {
	return advanced5{
		DTIM:            o.number("DtimInterval"),
		GuardInterval:   o.named("ShortGI", guardIntervals),
		PMF:             o.form.Get("Pmf"),
		Beamforming:     o.on("Beamforming"),
		AirtimeFairness: o.on("AirtimeFairness"),
		SCS:             o.on("EnableScs"),
		SmartDFS:        o.on("EnableSDfs"),
		TDWR:            o.on("EnableTDWR"),
		Roaming:         o.on("EnableRoaming"),
	}
}

func checkCommon(dtim int, guard, pmf string) error {
	if dtim < 1 || dtim > 10 {
		return errors.New("dtim must be from 1 to 10")
	}
	if _, ok := codeOf(guardIntervals, guard); !ok {
		return fmt.Errorf("guard-interval cannot be %q", guard)
	}
	if pmf != "disabled" && pmf != "optional" && pmf != "required" {
		return fmt.Errorf("pmf cannot be %q", pmf)
	}
	return nil
}

func (o *othersPage) advancedForm24(a advanced24) (url.Values, error) {
	if err := checkCommon(a.DTIM, a.GuardInterval, a.PMF); err != nil {
		return nil, err
	}
	if n := a.FragmentThreshold; n < 256 || n > 2346 || n%2 != 0 {
		return nil, errors.New("fragment-threshold must be an even number from 256 to 2346")
	}
	preamble, ok := codeOf(preambles, a.Preamble)
	if !ok {
		return nil, fmt.Errorf("preamble cannot be %q", a.Preamble)
	}
	guard, _ := codeOf(guardIntervals, a.GuardInterval)
	form := maps.Clone(o.form)
	form.Set("FragThreshold", strconv.Itoa(a.FragmentThreshold))
	form.Set("TxPreamble", preamble)
	form.Set("DtimPeriod", strconv.Itoa(a.DTIM))
	form.Set("HT_GI", guard)
	form.Set("Coexistence", bit(a.Coexistence))
	form.Set("Pmf", a.PMF)
	form.Set("EnableUniqueSSID", bit(a.UniqueSSID))
	return form, o.err
}

func (o *othersPage) advancedForm5(a advanced5) (url.Values, error) {
	if err := checkCommon(a.DTIM, a.GuardInterval, a.PMF); err != nil {
		return nil, err
	}
	if now := o.advanced5(); o.jsVar("AutoChannel") == "0" && (a.SCS && !now.SCS || a.SmartDFS && !now.SmartDFS) {
		return nil, errors.New("scs and smart-dfs need an automatic channel: router-admin wifi radio 5 --channel auto")
	}
	guard, _ := codeOf(guardIntervals, a.GuardInterval)
	form := maps.Clone(o.form)
	form.Set("DtimInterval", strconv.Itoa(a.DTIM))
	form.Set("ShortGI", guard)
	form.Set("Pmf", a.PMF)
	form.Set("Beamforming", bit(a.Beamforming))
	form.Set("AirtimeFairness", bit(a.AirtimeFairness))
	form.Set("EnableScs", strconv.FormatBool(a.SCS))
	form.Set("EnableSDfs", bit(a.SmartDFS))
	form.Set("EnableTDWR", bit(a.TDWR))
	form.Set("EnableRoaming", bit(a.Roaming))
	return form, o.err
}

// advancedSetting implements router.Setting for the page of either radio.
type advancedSetting[T comparable] struct {
	writer
	band band
	read func(*othersPage) T
	form func(*othersPage, T) (url.Values, error)
	// warn returns the side effects of a change, and whether it changes the
	// main networks of both bands.
	warn func(before, after T) (warnings []string, networks bool)
}

var _ router.Impacter[router.Edit[advanced5]] = advancedSetting[advanced5]{}

func (d device) advanced24() advancedSetting[advanced24] {
	return advancedSetting[advanced24]{d.writer("extra wifi-advanced-2.4"), bands[0], (*othersPage).advanced24, (*othersPage).advancedForm24,
		func(b, a advanced24) ([]string, bool) {
			switch {
			case a.UniqueSSID && !b.UniqueSSID:
				return []string{"the main 5GHz network gets the name, key and security of the 2.4GHz one, and its devices must join again"}, true
			case b.UniqueSSID && !a.UniqueSSID:
				return []string{"the router stops moving devices to the best band, and each band has its own settings from now on"}, false
			}
			return nil, false
		}}
}

func (d device) advanced5() advancedSetting[advanced5] {
	return advancedSetting[advanced5]{d.writer("extra wifi-advanced-5"), bands[1], (*othersPage).advanced5, (*othersPage).advancedForm5,
		func(advanced5, advanced5) ([]string, bool) { return nil, false }}
}

func (s advancedSetting[T]) Get(ctx context.Context) (T, error) {
	var none T
	o, err := s.othersPage(ctx, s.band)
	if err != nil {
		return none, err
	}
	return s.read(o), o.err
}

func (s advancedSetting[T]) Check(ctx context.Context, e router.Edit[T]) error {
	_, err := s.prepare(ctx, e)
	return err
}

func (s advancedSetting[T]) Apply(ctx context.Context, e router.Edit[T]) error {
	form, err := s.prepare(ctx, e)
	if err != nil {
		return err
	}
	return s.post(ctx, "/cgi-bin/"+s.band.radio+"_others.cgi", form)
}

func (s advancedSetting[T]) prepare(ctx context.Context, e router.Edit[T]) (url.Values, error) {
	if e.Before == nil || e.After == nil {
		return nil, errEmptyEdit
	}
	o, err := s.othersPage(ctx, s.band)
	if err != nil {
		return nil, err
	}
	if s.read(o) != *e.Before {
		return nil, router.ErrStale
	}
	return s.form(o, *e.After)
}

// Impact implements router.Impacter.
func (s advancedSetting[T]) Impact(ctx context.Context, e router.Edit[T]) (router.Impact, error) {
	warnings := []string{fmt.Sprintf("the %s WiFi restarts, which takes around a minute", s.band.name)}
	more, networks := s.warn(*e.Before, *e.After)
	own, err := s.ownStations(ctx)
	if err != nil {
		return router.Impact{}, err
	}
	out := router.Impact{Warning: strings.Join(append(warnings, more...), "; "), Settle: wifiSettle}
	for _, x := range own {
		if networks && x.Radio != s.band.radio {
			out.Lockout = true
		}
		if networks || x.Radio == s.band.radio {
			out.Reconnect = &router.Reconnect{}
		}
	}
	return out, nil
}
