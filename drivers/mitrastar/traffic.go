package mitrastar

import (
	"context"
	"fmt"

	"github.com/jamezrin/router-admin-cli/router"
)

func (d device) traffic(ctx context.Context) ([]router.Traffic, error) {
	// The traffic table identifies connections only by position, in the same
	// order as the WAN table, which has their names.
	wans, err := d.wan(ctx)
	if err != nil {
		return nil, err
	}
	p, err := d.page(ctx, "traffic_wan_frame2.cgi")
	if err != nil {
		return nil, err
	}
	var out []router.Traffic
	for i := 0; p.has(fmt.Sprintf("Connect_Interface_%d", i)); i++ {
		name := fmt.Sprintf("WAN%d", i+1)
		if i < len(wans) && wans[i].Encapsulation == p.text(fmt.Sprintf("Connect_Interface_%d", i)) {
			name = wans[i].Name
		}
		out = append(out, router.Traffic{
			Interface:     name,
			SentBytes:     p.uint(fmt.Sprintf("SendBytes_count_%d", i)),
			ReceivedBytes: p.uint(fmt.Sprintf("RecvBytes_counts_%d", i)),
		})
	}
	if len(out) == 0 {
		p.fail("no WAN traffic found")
	}
	if p.err != nil {
		return nil, p.err
	}

	p, err = d.page(ctx, "traffic_lan_frame.cgi")
	if err != nil {
		return nil, err
	}
	if !p.has("LAN1_BytesSent") {
		p.fail("no LAN traffic found")
	}
	for i := 1; p.has(fmt.Sprintf("LAN%d_BytesSent", i)); i++ {
		out = append(out, router.Traffic{
			Interface:     fmt.Sprintf("LAN%d", i),
			SentBytes:     p.uint(fmt.Sprintf("LAN%d_BytesSent", i)),
			ReceivedBytes: p.uint(fmt.Sprintf("LAN%d_BytesReceived", i)),
		})
	}
	return out, p.err
}
