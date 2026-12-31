package openwrt

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

// board is the answer of "system board".
type board struct {
	Model   string  `json:"model"`
	Release release `json:"release"`
}

func (d device) board(ctx context.Context) (b board, err error) {
	if err = d.call(ctx, "system", "board", nil, &b); err == nil && b.Release.Version == "" {
		err = fmt.Errorf("system board: %w", errUnexpected)
	}
	return b, err
}

func (d device) status(ctx context.Context) (router.Status, error) {
	var info struct {
		Uptime int64 `json:"uptime"`
		Memory struct {
			Total     int64 `json:"total"`
			Available int64 `json:"available"`
		} `json:"memory"`
	}
	// The load is not a percentage of the CPU, so it is left out.
	b, err := d.board(ctx)
	if err != nil {
		return router.Status{}, err
	}
	if err := d.call(ctx, "system", "info", nil, &info); err != nil {
		return router.Status{}, err
	}
	s := router.Status{Model: b.Model, Firmware: b.Release.Description, UptimeSeconds: info.Uptime}
	if m := info.Memory; m.Total > 0 {
		used := int(100 * (m.Total - m.Available) / m.Total)
		s.MemoryPercent = &used
	}
	s.Ports, err = d.ports(ctx)
	return s, err
}

// ports lists the Ethernet ports that the router came configured with. Those of
// older routers with an internal switch are not known.
func (d device) ports(ctx context.Context) ([]router.Port, error) {
	type role struct {
		Device string   `json:"device"`
		Ports  []string `json:"ports"`
	}
	var layout struct {
		Network map[string]role `json:"network"`
	}
	if err := d.call(ctx, "luci-rpc", "getBoardJSON", nil, &layout); err != nil {
		return nil, err
	}
	devices, err := d.netDevices(ctx)
	if err != nil {
		return nil, err
	}
	var out []router.Port
	for _, name := range []string{"lan", "wan"} {
		r := layout.Network[name]
		if len(r.Ports) == 0 {
			r.Ports = []string{r.Device}
		}
		for _, port := range r.Ports {
			dev, ok := devices[port]
			if !ok || strings.Contains(port, ".") || slices.ContainsFunc(out, func(p router.Port) bool { return p.Name == port }) {
				continue
			}
			p := router.Port{Name: port, Up: dev.Link.Carrier}
			if p.Up && dev.Link.Speed > 0 {
				p.Rate = fmt.Sprintf("%dM", dev.Link.Speed)
				if dev.Link.Duplex != "" {
					p.Rate += "/" + strings.ToUpper(dev.Link.Duplex[:1]) + dev.Link.Duplex[1:]
				}
			}
			out = append(out, p)
		}
	}
	return out, nil
}
