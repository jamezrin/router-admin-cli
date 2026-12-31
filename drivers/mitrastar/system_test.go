package mitrastar

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func sessionTimeout(d time.Duration) *router.SystemSettings {
	return &router.SystemSettings{SessionTimeout: router.Duration(d)}
}

func pickSystem(r *router.Router) router.Reader[router.SystemSettings] { return r.System.Settings }

func TestSessionTimeout(t *testing.T) {
	now := sessionTimeout(5 * time.Minute)
	refused := func(d time.Duration, want string) drivertest.Refusal[router.SystemSettings] {
		return drivertest.Refusal[router.SystemSettings]{Edit: router.Edit[router.SystemSettings]{Before: now, After: sessionTimeout(d)}, Want: want}
	}
	prepare := func(f *fakePanel) {
		f.onPost = func(path string, form url.Values) string {
			f.pages[path] = fill(t, fixture(t, systemPage+".html"), map[string]string{"StdioTimeout": form.Get("StdioTimeout")})
			return ""
		}
	}
	drivertest.RunSetting(t, panelSuite(prepare), pickSystem, drivertest.Edits[router.SystemSettings]{
		Valid: map[string]router.Edit[router.SystemSettings]{"longer": {Before: now, After: sessionTimeout(10 * time.Minute)}},
		Stale: router.Edit[router.SystemSettings]{Before: sessionTimeout(time.Hour), After: now},
		Refused: map[string]drivertest.Refusal[router.SystemSettings]{
			"zero":     refused(0, "from 1m"),
			"too long": refused(1e6*time.Second, "from 1m"),
			"fraction": refused(90*time.Second+time.Millisecond, "units of 1s"),
		},
	})
}

func TestSessionTimeoutUnits(t *testing.T) {
	for unit, want := range map[string]time.Duration{"(minutes)": 300 * time.Minute, "Segundos": 5 * time.Minute, "": 0, "hours": 0, "minutes or seconds": 0} {
		page := strings.Replace(fixture(t, systemPage+".html"), "(seconds)", unit, 1)
		v, err := saved(t, map[string]string{systemPage: page}).System.Settings.Get(t.Context())
		if (err == nil) != (want != 0) || (err == nil && v != *sessionTimeout(want)) {
			t.Errorf("%q: got %v, %v", unit, v, err)
		}
	}
	f := newFakePanel(t)
	f.pages["/cgi-bin/"+systemPage] = strings.Replace(fixture(t, systemPage+".html"), "(seconds)", "(minutes)", 1)
	s, _ := router.Changeable(f.open(t).System.Settings)
	if err := s.Apply(t.Context(), router.Edit[router.SystemSettings]{Before: sessionTimeout(300 * time.Minute), After: sessionTimeout(10 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	wantPosts(t, f, "/cgi-bin/system.cgi?StdioTimeout=10&adminFlag=1")
}
