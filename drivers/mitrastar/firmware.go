package mitrastar

import (
	"context"
	"regexp"
	"strconv"

	"github.com/jamezrin/router-admin-cli/router"
)

// Upgrading is left out on purpose. The two pages that do it send different
// fields, neither checks the model of the file, and a wrong one may leave the
// router useless.

var (
	freeSpaceRe = regexp.MustCompile(`var freeSpace = (\d+);`)
	isCallingRe = regexp.MustCompile(`var isCalling = "([01])";`)
)

func (d device) firmwareInfo(ctx context.Context) (router.Firmware, error) {
	s, err := d.status(ctx)
	if err != nil {
		return router.Firmware{}, err
	}
	p, err := d.page(ctx, "firewareUpgrade.cgi")
	if err != nil {
		return router.Firmware{}, err
	}
	f := router.Firmware{Model: s.Model, Version: p.text("CurrentFWVerion_FWUpload_Ver")}
	if f.MaxUpload, err = strconv.ParseInt(p.find(freeSpaceRe, "free space"), 10, 64); err != nil {
		p.fail("free space is not a number")
	}
	if p.find(isCallingRe, "phone status") == "1" {
		f.Busy = "there is a phone call"
	}
	return f, p.err
}
