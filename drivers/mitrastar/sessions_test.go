package mitrastar

import (
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

func TestSessions(t *testing.T) {
	const totalRow = "<tr>\n<td colspan=\"4\""
	none := fixture(t, "traffic_nat.cgi.html")
	some := strings.Replace(strings.Replace(none, "Total : 0", "Total : 45", 1), totalRow,
		"<tr><td>nas</td><td>192.168.1.40</td><td>02:00:00:00:00:AA</td><td>42</td></tr>"+
			"<tr><td>&nbsp;</td><td>192.168.1.41</td><td>02:00:00:00:00:BB</td><td>3</td></tr>"+totalRow, 1)
	read := func(page string) router.Lister[router.ClientSessions] {
		return saved(t, map[string]string{"traffic_nat.cgi": page}).NAT.Sessions
	}
	if got := list(t, read(none)); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
	equal(t, list(t, read(some)), []router.ClientSessions{
		{Name: "nas", IP: ip("192.168.1.40"), MAC: "02:00:00:00:00:aa", Sessions: 42},
		{IP: ip("192.168.1.41"), MAC: "02:00:00:00:00:bb", Sessions: 3},
	})
	for name, page := range map[string]string{
		"other page":     "<html></html>",
		"total, no rows": strings.Replace(none, "Total : 0", "Total : 45", 1),
		"missing cell":   strings.Replace(some, "<td>192.168.1.41</td>", "", 1),
		"bad count":      strings.Replace(some, "<td>42</td>", "<td>many</td>", 1),
	} {
		if got, err := read(page).List(t.Context()); err == nil {
			t.Errorf("%s: got %v, want an error", name, got)
		}
	}
}
