package mitrastar

import (
	"context"
	"fmt"
	"net/url"

	"github.com/jamezrin/router-admin-cli/router"
)

// multicast has the IGMP settings of the LAN. The page offers a single version,
// labelled "IGMP v1/IGMP v2".
type multicast struct {
	IGMP       bool `json:"igmp" help:"pass multicast on with IGMP v1 or v2, as the operator's TV needs"`
	Snooping   bool `json:"snooping" help:"send multicast only to the ports that ask for it"`
	QuickLeave bool `json:"quick_leave" help:"stop sending as soon as a device leaves; only used with snooping"`
}

// multicastSettings implements router.Setting.
type multicastSettings struct{ writer }

var _ router.Impacter[router.Edit[multicast]] = multicastSettings{}

func (s multicastSettings) Get(ctx context.Context) (multicast, error) {
	f, err := s.lanSetup(ctx)
	if err != nil {
		return multicast{}, err
	}
	return f.multicastSettings()
}

func (s multicastSettings) Check(ctx context.Context, e router.Edit[multicast]) error {
	_, err := s.prepare(ctx, e)
	return err
}

func (s multicastSettings) Apply(ctx context.Context, e router.Edit[multicast]) error {
	form, err := s.prepare(ctx, e)
	if err != nil {
		return err
	}
	return s.post(ctx, "/cgi-bin/"+lanSetupPage, form)
}

func (s multicastSettings) Impact(context.Context, router.Edit[multicast]) (router.Impact, error) {
	return router.Impact{Warning: "the operator's TV depends on multicast, and may freeze or stop"}, nil
}

func (s multicastSettings) prepare(ctx context.Context, e router.Edit[multicast]) (url.Values, error) {
	return editForm(ctx, e, s.lanSetup, lanForm.multicastSettings, func(f *lanForm, _, after multicast) error {
		f.multicast, f.igmpSnooping, f.igmpLeave = bit(after.IGMP), after.Snooping, after.QuickLeave
		return nil
	})
}

func (f lanForm) multicastSettings() (multicast, error) {
	if f.multicast != "0" && f.multicast != "1" {
		return multicast{}, fmt.Errorf("%s: multicast mode %q not recognised", lanSetupPage, f.multicast)
	}
	return multicast{IGMP: f.multicast == "1", Snooping: f.igmpSnooping, QuickLeave: f.igmpLeave}, nil
}

// rip has the settings of the RIP routing protocol on the LAN.
type rip struct {
	Direction string `json:"direction" help:"whether routes are sent to other routers, learnt from them, or both" enum:"off,in,out,both"`
	Version   int    `json:"version" help:"1 or 2; not used while the direction is off"`
}

// ripSettings implements router.Setting.
type ripSettings struct{ writer }

var ripDirections = map[string]string{"None": "off", "IN Only": "in", "OUT Only": "out", "Both": "both"}

func (s ripSettings) Get(ctx context.Context) (rip, error) {
	f, err := s.lanSetup(ctx)
	if err != nil {
		return rip{}, err
	}
	return f.ripSettings()
}

func (s ripSettings) Check(ctx context.Context, e router.Edit[rip]) error {
	_, err := s.prepare(ctx, e)
	return err
}

func (s ripSettings) Apply(ctx context.Context, e router.Edit[rip]) error {
	form, err := s.prepare(ctx, e)
	if err != nil {
		return err
	}
	return s.post(ctx, "/cgi-bin/"+lanSetupPage, form)
}

func (s ripSettings) prepare(ctx context.Context, e router.Edit[rip]) (url.Values, error) {
	return editForm(ctx, e, s.lanSetup, lanForm.ripSettings, func(f *lanForm, _, after rip) error {
		if after.Version != 1 && after.Version != 2 {
			return fmt.Errorf("there is no RIP version %d here, only 1 and 2", after.Version)
		}
		f.rip = fmt.Sprintf("RIP%d", after.Version)
		for sent, name := range ripDirections {
			if name == after.Direction {
				f.ripDirection = sent
				return nil
			}
		}
		return fmt.Errorf("%q is not a RIP direction", after.Direction)
	})
}

func (f lanForm) ripSettings() (rip, error) {
	version := map[string]int{"RIP1": 1, "RIP2": 2}[f.rip]
	direction := ripDirections[f.ripDirection]
	if version == 0 || direction == "" {
		return rip{}, fmt.Errorf("%s: RIP settings %q, %q not recognised", lanSetupPage, f.rip, f.ripDirection)
	}
	return rip{Direction: direction, Version: version}, nil
}
