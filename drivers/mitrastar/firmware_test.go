package mitrastar

import (
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

func TestFirmware(t *testing.T) {
	want := router.Firmware{Model: "GPT-2742GX4X5v6", Version: "GL_g2.5_100XNT0b23", MaxUpload: 30000000}
	equal(t, get(t, saved(t, nil).System.Firmware), want)

	page := strings.Replace(fixture(t, "firewareUpgrade.cgi.html"), `isCalling = "0"`, `isCalling = "1"`, 1)
	if f := get(t, saved(t, map[string]string{"firewareUpgrade.cgi": page}).System.Firmware); f.Busy == "" {
		t.Error("the phone call was not noticed")
	}
}
