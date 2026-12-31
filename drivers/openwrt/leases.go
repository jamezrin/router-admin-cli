package openwrt

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

var hostNameRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// ignoreDevice is the address of a device that the router must not answer.
const ignoreDevice = "ignore"

// lease is a static lease and its section.
type lease struct {
	router.StaticLease
	section section
}

// leases reads the known hosts of the DHCP server. Some may have several MAC
// addresses, which are separated by spaces, a DUID or only a name, and no IPv4
// address.
func (d device) leases(ctx context.Context) ([]lease, error) {
	sections, err := d.sections(ctx, "dhcp", "host")
	if err != nil {
		return nil, err
	}
	var out []lease
	for _, s := range sections {
		l := router.StaticLease{ID: s.name, Name: s.get("name"), Enabled: s.on("enable", true),
			MAC:  strings.ToLower(strings.Join(s.options["mac"].words(), " ")),
			DUID: strings.ToLower(strings.Join(s.options["duid"].words(), " "))}
		if v := s.get("ip"); v != "" && v != ignoreDevice {
			if l.IP, err = netip.ParseAddr(v); err != nil {
				return nil, fmt.Errorf("static lease %s: %q is not an address", s.name, v)
			}
		}
		out = append(out, lease{l, s})
	}
	return out, nil
}

// leaseEditor implements router.Editor.
type leaseEditor struct {
	editor[router.StaticLease]
}

var _ router.Impacter[router.Edit[router.StaticLease]] = leaseEditor{}

func (l leaseEditor) List(ctx context.Context) ([]router.StaticLease, error) {
	leases, err := l.leases(ctx)
	var out []router.StaticLease
	for _, v := range leases {
		out = append(out, v.StaticLease)
	}
	return out, err
}

func (l leaseEditor) Check(ctx context.Context, e router.Edit[router.StaticLease]) error {
	_, err := l.prepare(ctx, e)
	return err
}

func (l leaseEditor) Apply(ctx context.Context, e router.Edit[router.StaticLease]) error {
	c, err := l.prepare(ctx, e)
	if err != nil {
		return err
	}
	return l.commit(ctx, c)
}

// prepare checks e against the current leases and returns the change that makes
// it. Only the options that differ are written.
func (l leaseEditor) prepare(ctx context.Context, e router.Edit[router.StaticLease]) (change, error) {
	if e.Before == nil && e.After == nil {
		return change{}, errEmptyEdit
	}
	leases, err := l.leases(ctx)
	if err != nil {
		return change{}, err
	}
	var old lease
	if e.Before != nil {
		i := slices.IndexFunc(leases, func(v lease) bool { return v.StaticLease == *e.Before })
		if i < 0 {
			return change{}, router.ErrStale
		}
		old = leases[i]
		leases = slices.Delete(leases, i, i+1)
	}
	if e.After == nil {
		return deleteSection("dhcp", old.section.name), nil
	}
	n, err := l.network(ctx)
	if err != nil {
		return change{}, err
	}
	values, err := leaseOptions(old, *e.After, n)
	if err != nil {
		return change{}, err
	}
	if err := checkUnique(leases, old.StaticLease, *e.After); err != nil {
		return change{}, err
	}
	if e.Before == nil {
		return addSection("dhcp", "host", values), nil
	}
	return setOptions("dhcp", old.section.name, values), nil
}

// leaseOptions checks the fields of a that differ from old, which is empty for
// a new lease, and returns the options that change them.
func leaseOptions(old lease, a router.StaticLease, n network) (map[string]any, error) {
	v := map[string]any{}
	isNew := old.ID == ""
	if isNew {
		old.Enabled = true // the default
	}
	if a.DUID != old.DUID {
		return nil, errors.New("the DUID of a lease cannot be changed")
	}
	if a.Name != old.Name {
		if !hostNameRe.MatchString(a.Name) {
			return nil, errors.New("the name must be a host name: letters, digits and dashes")
		}
		v["name"] = a.Name
	}
	if a.MAC != old.MAC || isNew {
		// Another MAC would leave the rest of what identifies the old device.
		if !isNew && (len(strings.Fields(old.MAC)) != 1 || old.DUID != "") {
			return nil, errors.New("this lease does not identify its device by a single MAC address, so that cannot be changed: remove it and add another")
		}
		hw, err := net.ParseMAC(a.MAC)
		if err != nil || len(hw) != 6 || hw[0]&1 != 0 {
			return nil, fmt.Errorf("%q is not the MAC address of a device", a.MAC)
		}
		if old.section.options["mac"].isList {
			v["mac"] = []string{a.MAC}
		} else {
			v["mac"] = a.MAC
		}
	}
	if a.IP != old.IP || isNew {
		if old.section.get("ip") == ignoreDevice {
			return nil, errors.New("this lease makes the router ignore the device, so it cannot have an address: remove it and add another")
		}
		if !a.IP.Is4() {
			return nil, errors.New("the address must be an IPv4 address")
		}
		_, p, ok := n.local(a.IP)
		if !ok {
			return nil, fmt.Errorf("%s is not in a local network of the router", a.IP)
		}
		if err := checkHost(a.IP, p); err != nil {
			return nil, err
		}
		v["ip"] = a.IP.String()
	}
	if a.Enabled != old.Enabled {
		v["enable"] = formatBool(a.Enabled)
	}
	return v, nil
}

// checkUnique refuses an address that another lease has. With two for the same
// IP, the DHCP server does not even start.
func checkUnique(others []lease, old, a router.StaticLease) error {
	if !a.Enabled || a.MAC == old.MAC && a.IP == old.IP && a.Enabled == old.Enabled {
		return nil
	}
	for _, o := range others {
		if !o.Enabled {
			continue
		}
		if a.IP.IsValid() && o.IP == a.IP {
			return fmt.Errorf("%s is already reserved for %s", a.IP, cmp.Or(o.MAC, o.DUID, o.Name))
		}
		for _, mac := range strings.Fields(a.MAC) {
			if slices.Contains(strings.Fields(o.MAC), mac) {
				return fmt.Errorf("%s already has a lease: %s", mac, o.ID)
			}
		}
	}
	return nil
}
