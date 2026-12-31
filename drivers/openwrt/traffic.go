package openwrt

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/jamezrin/router-admin-cli/router"
)

// netDevice is a network device of the system: a port, a bridge, a WiFi
// network or a tunnel.
type netDevice struct {
	Wireless bool   `json:"wireless"`
	MAC      string `json:"mac"`
	Flags    struct {
		Loopback bool `json:"loopback"`
	} `json:"flags"`
	Link struct {
		Carrier bool   `json:"carrier"`
		Speed   int    `json:"speed"` // in Mbit/s, or -1
		Duplex  string `json:"duplex"`
	} `json:"link"`
	Stats *struct {
		Received uint64 `json:"rx_bytes"`
		Sent     uint64 `json:"tx_bytes"`
	} `json:"stats"`
}

// netDevices returns the devices by name.
func (d device) netDevices(ctx context.Context) (map[string]netDevice, error) {
	var v map[string]netDevice
	if err := d.call(ctx, "luci-rpc", "getNetworkDevices", nil, &v); err != nil {
		return nil, err
	}
	if len(v) == 0 { // there is always a loopback device
		return nil, fmt.Errorf("network devices: %w", errUnexpected)
	}
	return v, nil
}

func (d device) traffic(ctx context.Context) ([]router.Traffic, error) {
	devices, err := d.netDevices(ctx)
	if err != nil {
		return nil, err
	}
	var out []router.Traffic
	for _, name := range slices.Sorted(maps.Keys(devices)) {
		if v := devices[name]; !v.Flags.Loopback && v.Stats != nil {
			out = append(out, router.Traffic{Interface: name, SentBytes: v.Stats.Sent, ReceivedBytes: v.Stats.Received})
		}
	}
	return out, nil
}
