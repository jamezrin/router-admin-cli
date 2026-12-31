package mitrastar

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

// fakeNames gives clients the names that are posted to the network map.
type fakeNames struct {
	names  map[string]string // by number of client
	forms  []string
	ignore bool
}

func (f *fakeNames) post(r *http.Request) {
	_ = r.ParseForm()
	f.forms = append(f.forms, r.PostForm.Encode())
	if !f.ignore {
		f.names["MLG_HostName_"+next(r.PostForm.Get("clientIndex"))] = r.PostForm.Get("DevName")
	}
}

func next(s string) string {
	var n int
	fmt.Sscan(s, &n)
	return fmt.Sprint(n + 1)
}

func (f *fakeNames) table(page string) string {
	for id, name := range f.names {
		before, after, _ := strings.Cut(page, `id="`+id+`">`)
		_, after, _ = strings.Cut(after, "<")
		page = before + `id="` + id + `">` + name + "<" + after
	}
	return page
}

func rename(r *router.Router) router.Action[router.ClientName, router.None] {
	return r.Network.RenameClient
}

func TestRenameClient(t *testing.T) {
	t.Parallel()
	f := newFakeRouter(t)
	r := open(t, f)
	in := router.ClientName{MAC: "02:00:00:00:00:13", Name: "Living room TV"}
	if err := router.Run(t.Context(), rename(r), in, nil); err != nil {
		t.Fatal(err)
	}
	// The type of device, 2, is kept.
	equal(t, f.names.forms, []string{"DevIpaddr=192.168.1.103&DevName=Living+room+TV&DevSelect=2&MACaddr=02%3A00%3A00%3A00%3A00%3A13&clientIndex=2&sessionKey=&submitSave=1"})
	equal(t, list(t, r.Network.Clients)[2].Name, in.Name)

	f = newFakeRouter(t)
	f.names.ignore = true
	if err := router.Run(t.Context(), rename(open(t, f)), in, nil); err == nil || !strings.Contains(err.Error(), router.ErrUnverified.Error()) {
		t.Errorf("got %v for an ignored name, want ErrUnverified", err)
	}

	refuse := func(mac, name, want string) drivertest.RefusedInput[router.ClientName] {
		return drivertest.RefusedInput[router.ClientName]{In: router.ClientName{MAC: mac, Name: name}, Want: want}
	}
	drivertest.RunAction(t, suite, rename, drivertest.Inputs[router.ClientName]{
		Valid: map[string]router.ClientName{"name": in, "unnamed": {MAC: "02:00:00:00:00:12", Name: "nas"}},
		Refused: map[string]drivertest.RefusedInput[router.ClientName]{
			"unknown":    refuse("02:00:00:00:00:99", "tv", "does not know"),
			"empty":      refuse(in.MAC, "", "a name must have"),
			"quote":      refuse(in.MAC, "Ann's", "a name must have"),
			"not ascii":  refuse(in.MAC, "salón", "a name must have"),
			"long":       refuse(in.MAC, strings.Repeat("a", 64), "a name must have"),
			"with space": refuse(in.MAC, " tv", "a name must have"),
		},
	})
}

func TestChangedMapFails(t *testing.T) {
	for _, page := range []string{"<html></html>", strings.Replace(fixture(t, "network_map_draw.cgi.html"), "showElement(", "renamed(", 1)} {
		a := rename(saved(t, map[string]string{mapListPage: page}))
		if err := a.Check(t.Context(), router.ClientName{MAC: "02:00:00:00:00:13", Name: "tv"}); err == nil || !strings.Contains(err.Error(), mapListPage) {
			t.Errorf("got %v, want an error about the page", err)
		}
	}
}
