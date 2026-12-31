package mitrastar

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

// conditionalPool is a DHCP range only for devices whose vendor id, DHCP option
// 60, matches. The operator uses them for its TV decoders. There are always two,
// and those that are off may have blank fields.
type conditionalPool struct {
	ID       string     `json:"id"`
	Enabled  bool       `json:"enabled"`
	Start    netip.Addr `json:"start,omitzero" help:"first address"`
	End      netip.Addr `json:"end,omitzero" help:"last address"`
	Gateway  netip.Addr `json:"gateway,omitzero"`
	Netmask  netip.Addr `json:"netmask,omitzero"`
	DNS1     netip.Addr `json:"dns1,omitzero" help:"empty if none, or if the pool gives those of the LAN"`
	DNS2     netip.Addr `json:"dns2,omitzero"`
	VendorID string     `json:"vendor_id" help:"DHCP option 60 of the devices"`
	Match    string     `json:"match" help:"how the vendor id is compared" enum:"exact,prefix,suffix,substring"`
	Exclude  bool       `json:"exclude" help:"use the pool for the devices that do not match"`

	Option77Enabled  bool   `json:"option77_enabled" help:"also compare the user class, DHCP option 77"`
	Option77         string `json:"option77"`
	Option240Enabled bool   `json:"option240_enabled" help:"send DHCP option 240, which TV decoders need"`
	Option240        string `json:"option240"`
}

// WithoutID keeps the id, as it never changes. Of a pool that is off it keeps
// nothing else, as the page then sends blanks, so its range may be forgotten.
func (p conditionalPool) WithoutID() conditionalPool {
	if !p.Enabled {
		return conditionalPool{ID: p.ID}
	}
	return p
}

// poolEditor implements router.Editor.
type poolEditor struct{ writer }

var _ router.Impacter[router.Edit[conditionalPool]] = poolEditor{}

func (ed poolEditor) List(ctx context.Context) ([]conditionalPool, error) {
	f, err := ed.lanSetup(ctx)
	if err != nil {
		return nil, err
	}
	var out []conditionalPool
	for i := range f.pools {
		p, err := f.pool(i)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (ed poolEditor) Check(ctx context.Context, e router.Edit[conditionalPool]) error {
	_, err := ed.prepare(ctx, e)
	return err
}

func (ed poolEditor) Apply(ctx context.Context, e router.Edit[conditionalPool]) error {
	form, err := ed.prepare(ctx, e)
	if err != nil {
		return err
	}
	return ed.post(ctx, "/cgi-bin/"+lanSetupPage, form)
}

func (ed poolEditor) Impact(_ context.Context, e router.Edit[conditionalPool]) (router.Impact, error) {
	if e.Before.Enabled && !e.After.Enabled {
		return router.Impact{Warning: "the TV decoders that use this pool may stop working, and the router may forget its range: write it down"}, nil
	}
	return router.Impact{Warning: "the TV decoders that use these pools may stop working until they are restarted, or if the values are wrong"}, nil
}

func (ed poolEditor) prepare(ctx context.Context, e router.Edit[conditionalPool]) (url.Values, error) {
	if e.Before == nil || e.After == nil {
		return nil, errors.New("the router always has two conditional pools: turn one off or change it instead")
	}
	i := strings.Index("12", e.Before.ID)
	if len(e.Before.ID) != 1 || i < 0 {
		return nil, router.ErrStale
	}
	if e.After.ID != e.Before.ID {
		return nil, errors.New("the id of a pool cannot be changed")
	}
	return editForm(ctx, e, ed.lanSetup,
		func(f lanForm) (conditionalPool, error) { return f.pool(i) },
		func(f *lanForm, before, after conditionalPool) error { return f.pools[i].set(before, after) })
}

func (f lanForm) pool(i int) (conditionalPool, error) {
	p := f.pools[i]
	out := conditionalPool{
		ID:               string("12"[i]),
		Enabled:          p.active,
		Start:            optionalAddr(p.start),
		End:              optionalAddr(p.end),
		Gateway:          optionalAddr(p.gateway),
		Netmask:          optionalAddr(p.mask),
		VendorID:         p.vendor,
		Match:            strings.ToLower(p.match),
		Exclude:          p.exclude == "1",
		Option77Enabled:  p.option77On,
		Option240Enabled: p.option240On,
	}
	if !p.followsDNS[0] {
		out.DNS1 = optionalAddr(p.dns[0])
	}
	if !p.followsDNS[1] {
		out.DNS2 = optionalAddr(p.dns[1])
	}
	var err77, err240 error
	out.Option77, err77 = decodeOption(p.option77)
	out.Option240, err240 = decodeOption(p.option240)
	if err := errors.Join(err77, err240); err != nil {
		return out, fmt.Errorf("%s: conditional pool %s: option not recognised: %w", lanSetupPage, out.ID, err)
	}
	if out.Enabled && (!out.Start.IsValid() || !out.End.IsValid() || out.Match == "") {
		return out, fmt.Errorf("%s: conditional pool %s not recognised (the firmware may have changed)", lanSetupPage, out.ID)
	}
	return out, nil
}

// set changes only what differs, so that the rest is sent as it was read.
func (p *lanPool) set(before, after conditionalPool) error {
	p.active = after.Enabled
	setAddr := func(field *string, before, after netip.Addr) {
		if after != before {
			*field = noAddr
			if after.IsValid() {
				*field = after.String()
			}
		}
	}
	setAddr(&p.start, before.Start, after.Start)
	setAddr(&p.end, before.End, after.End)
	setAddr(&p.gateway, before.Gateway, after.Gateway)
	setAddr(&p.mask, before.Netmask, after.Netmask)
	for i, dns := range [2][2]netip.Addr{{before.DNS1, after.DNS1}, {before.DNS2, after.DNS2}} {
		if dns[0] == dns[1] {
			continue
		}
		if p.followsDNS[i] {
			return errors.New("this pool gives the DNS servers of the LAN: change them there")
		}
		if dns[1].IsValid() && !dns[1].Is4() {
			return fmt.Errorf("%s is not an IPv4 address", dns[1])
		}
		setAddr(&p.dns[i], dns[0], dns[1])
	}
	if after.Exclude != before.Exclude {
		p.exclude = bit(after.Exclude)
	}
	if after.Match != before.Match {
		match, ok := map[string]string{"exact": "Exact", "prefix": "Prefix", "suffix": "Suffix", "substring": "Substring"}[after.Match]
		if !ok {
			return fmt.Errorf("a vendor id cannot be compared by %q", after.Match)
		}
		p.match = match
	}
	for _, text := range []string{after.VendorID, after.Option77, after.Option240} {
		if len(text) > 256 || strings.ContainsFunc(text, func(r rune) bool { return r < ' ' || r > '~' }) {
			return errors.New("the vendor id and options take up to 256 plain characters")
		}
	}
	if after.Enabled && after.VendorID == "" {
		return errors.New("a conditional pool needs a vendor id")
	}
	p.vendor = after.VendorID
	p.option77On, p.option240On = after.Option77Enabled, after.Option240Enabled
	if after.Option77 != before.Option77 {
		p.option77 = base64.StdEncoding.EncodeToString([]byte(after.Option77))
	}
	if after.Option240 != before.Option240 {
		p.option240 = base64.StdEncoding.EncodeToString([]byte(after.Option240))
	}
	return nil
}

func decodeOption(s string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	return toUTF8(b), err
}
