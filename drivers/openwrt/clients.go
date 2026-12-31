package openwrt

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

// hint is what the router knows about a MAC address.
type hint struct {
	Name string       `json:"name"`
	IPv4 []netip.Addr `json:"ipaddrs"`
}

// hints returns every device that the router has seen, by MAC in lower case. It
// includes the router itself and those on the operator's side.
func (d device) hints(ctx context.Context) (map[string]hint, error) {
	var v map[string]hint
	if err := d.call(ctx, "luci-rpc", "getHostHints", nil, &v); err != nil {
		return nil, err
	}
	if len(v) == 0 {
		return nil, fmt.Errorf("devices: %w", errUnexpected)
	}
	out := make(map[string]hint, len(v))
	for mac, h := range v {
		out[strings.ToLower(mac)] = h
	}
	return out, nil
}

// clients lists the devices with an address in a local network.
func (d device) clients(ctx context.Context) ([]router.Client, error) {
	hints, err := d.hints(ctx)
	if err != nil {
		return nil, err
	}
	n, err := d.network(ctx)
	if err != nil {
		return nil, err
	}
	var out []router.Client
	for _, mac := range slices.Sorted(maps.Keys(hints)) {
		for _, ip := range hints[mac].IPv4 {
			if _, p, ok := n.local(ip); ok && ip != p.Addr() {
				out = append(out, router.Client{Name: hints[mac].Name, MAC: mac, IP: ip})
				break
			}
		}
	}
	return out, nil
}
