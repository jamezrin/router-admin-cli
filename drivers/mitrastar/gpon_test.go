package mitrastar

import (
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func TestGPONPasswordFormat(t *testing.T) {
	for in, want := range map[string]struct{ key, back string }{
		"OLDKEY":               {"4F4C444B455900000000", "OLDKEY"},
		"0123456789":           {"30313233343536373839", "0123456789"},
		"4f4c444b455900":       {"4F4C444B455900000000", "OLDKEY"},
		"00ff00ff00ff00ff00ff": {"00FF00FF00FF00FF00FF", "00FF00FF00FF00FF00FF"},
	} {
		key, err := encodeGPON(in)
		if err != nil || key != want.key {
			t.Errorf("%s: got %s, %v, want %s", in, key, err, want.key)
		}
		if back := decodeGPON(key); back != want.back {
			t.Errorf("%s: read back as %s, want %s", in, back, want.back)
		}
	}
	for _, in := range []string{"", "ñ", "a\n", "12345678901", "4f4c444b45590", "zzzzzzzzzzzzzz", strings.Repeat("0", 21)} {
		if key, err := encodeGPON(in); err == nil {
			t.Errorf("%q: got %s, want an error", in, key)
		}
	}
}

func TestGPONPassword(t *testing.T) {
	t.Parallel()
	pick := drivertest.Extension[router.Reader[gpon]]("gpon-password")
	password := func(s string) *gpon { return &gpon{router.NewSecret(s)} }
	now := password("OLDKEY")
	equal(t, get(t, pick(saved(t, nil))), *now)

	for name, page := range map[string]string{
		"xgpon":   `<script>var gponPasswd = "OLDKEY"; var xgponProduct = "1";</script>`,
		"invalid": `<script>var gponPasswd = "not hexadecimal"; var xgponProduct = "0";</script>`,
	} {
		_, err := pick(saved(t, map[string]string{gponPage: page})).Get(t.Context())
		if err == nil || strings.Contains(err.Error(), "OLDKEY") || strings.Contains(err.Error(), "not hexadecimal") {
			t.Errorf("%s: got %v, want an error without the password", name, err)
		}
	}

	type edit = router.Edit[gpon]
	valid := map[string]edit{
		"text": {Before: now, After: password("NEWKEY1")},
		// It is text for the router, but it must be confirmed all the same.
		"hexadecimal": {Before: now, After: password("4e45574b455931")},
	}
	drivertest.RunSetting(t, suite, pick, drivertest.Edits[gpon]{
		Valid: valid,
		Stale: edit{Before: password("OTHER"), After: now},
		Refused: map[string]drivertest.Refusal[gpon]{
			"empty edit":     {Want: "empty edit"},
			"no password":    {Edit: edit{Before: now, After: &gpon{}}, Want: "1 to 10"},
			"hidden":         {Edit: edit{Before: now, After: &gpon{router.HiddenSecret()}}, Want: "1 to 10"},
			"length":         {Edit: edit{Before: now, After: password("12345678901")}, Want: "14 or 20"},
			"not a hex text": {Edit: edit{Before: now, After: password("zzzzzzzzzzzzzz")}, Want: "14 or 20"},
		},
	})
	for name, e := range valid {
		form := saveForm(t, func(r *router.Router) error {
			return router.SaveSetting(t.Context(), pick(r).(router.Setting[gpon]), e)
		})
		equal(t, form, fields(t, "editFlag=1 GPONPassword=4E45574B455931000000 sessionKey="))
		c, err := router.PlanSetting(t.Context(), pick(saved(t, nil)).(router.Setting[gpon]), e)
		if err != nil || !c.Impact.Lockout || !strings.Contains(c.Impact.Warning, "cuts the fibre") {
			t.Errorf("%s: got %+v, %v, want a clear warning", name, c.Impact, err)
		}
	}
}
