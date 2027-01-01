package mitrastar

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"text/template"

	"github.com/jamezrin/router-admin-cli/router"
)

// fakeWiFi keeps the WiFi settings like the router. Its pages are the templates
// in testdata.
type fakeWiFi struct {
	Radios [2]fakeRadio
	Unique bool // whether the main networks share their settings
	// Shared is whether WPS and the filter lists are the same for all networks.
	Shared bool
	// TimeLimit is a setting of the 2.4GHz guests that this program ignores.
	TimeLimit string
	Guest     int // the network whose page is shown
	Schedule  router.WiFiSchedule
	OffTimes  []router.WiFiOffTime

	ignore bool // accept writes without applying them
	forms  []string
}

type fakeRadio struct {
	On             bool
	Channel, InUse int
	WPS            bool
	Networks       [4]fakeNetwork    // the last one is not in the panel
	Others         map[string]string // the fields of the page of that name
}

type fakeNetwork struct {
	SSID, Key, Mode      string
	On, Hidden, Isolated bool
	Filter               int // the code of its mode
	MACs                 []string
}

const (
	homeKey  = "correct horse battery"
	guestKey = "guests & friends 100%"
)

func newFakeWiFi() *fakeWiFi {
	home := fakeNetwork{SSID: "HomeNet", Key: homeKey, Mode: "WPA2PSK", On: true}
	guest := func(name string, on bool) fakeNetwork {
		return fakeNetwork{SSID: name, Key: guestKey, Mode: "WPA2PSK", On: on}
	}
	hidden := guest("Backhaul", true)
	others24 := map[string]string{
		"FragThreshold": "2346", "WirelessMode": "12", "TxPreamble": "1", "TxPower": "100", "HT_BW": "0",
		"DtimPeriod": "3", "HT_GI": "1", "Coexistence": "1", "Pmf": "disabled",
	}
	others5 := map[string]string{
		"Wirelessband": "11ax", "Bandwidth": "80", "DtimInterval": "3", "Pmf": "disabled", "ShortGI": "1", "Beamforming": "1",
		"EnableScs": "true", "EnableTDWR": "1", "AirtimeFairness": "1", "EnableSDfs": "0", "EnableRoaming": "1",
	}
	filtered := guest("Guest1", true)
	filtered.Filter, filtered.MACs = 2, []string{"02:00:00:00:00:AA", "02:00:00:00:00:BB"}
	return &fakeWiFi{TimeLimit: "0", OffTimes: []router.WiFiOffTime{nightOff, nap}, Radios: [2]fakeRadio{
		{On: true, InUse: 11, WPS: true, Others: others24, Networks: [4]fakeNetwork{home, guest("Guest1", false), guest("Guest2", false), hidden}},
		{On: true, InUse: 100, WPS: true, Others: others5, Networks: [4]fakeNetwork{home, filtered, guest("Guest2", false), hidden}},
	}}
}

// Small keys are slow to make, so tests share one.
var routerKey = sync.OnceValue(func() *rsa.PrivateKey {
	k, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		panic(err)
	}
	return k
})

// PublicKey is in the format of the pages, PEM in one line.
func (f *fakeWiFi) PublicKey() string {
	der, err := x509.MarshalPKIXPublicKey(&routerKey().PublicKey)
	if err != nil {
		panic(err)
	}
	return strings.ReplaceAll(string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), "\n", "")
}

// page returns the WiFi page at a path with a query, or false for other pages.
func (f *fakeWiFi) page(t testing.TB, path string) (string, bool) {
	t.Helper()
	u, err := url.Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Base(u.Path) + ".html"
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil || !strings.Contains(string(b), "{{") {
		return "", false
	}
	view := *f
	view.Guest, _ = strconv.Atoi(u.Query().Get("EditSSIDIdx") + u.Query().Get("ssididx"))
	tmpl := template.Must(template.New(name).Funcs(template.FuncMap{
		"bit": bit, "escape": url.PathEscape,
		"days":   func() []string { return scheduleDays },
		"hasDay": func(d router.Days, i int) bool { return d.Has(1 << i) },
		"inc":    func(i int) int { return i + 1 },
		"checked": func(on bool) string {
			if on {
				return "checked "
			}
			return ""
		},
		"selected": func(value, option string) string {
			if value == option {
				return `selected="selected"`
			}
			return ""
		},
	}).Parse(string(b)))
	var out strings.Builder
	if err := tmpl.Execute(&out, &view); err != nil {
		t.Fatal(err)
	}
	return out.String(), true
}

// write applies a form, which it keeps with its key in the clear.
func (f *fakeWiFi) write(t testing.TB, r *http.Request) {
	_ = r.ParseForm()
	v := r.PostForm
	if v.Has("PreSharedKey") {
		b, err := base64.StdEncoding.DecodeString(v.Get("PreSharedKey"))
		if err != nil {
			t.Errorf("key not in base64: %v", err)
		}
		key, err := rsa.DecryptPKCS1v15(nil, routerKey(), b) //nolint:staticcheck // as the router
		if err != nil {
			t.Errorf("key not encrypted for the router: %v", err)
		}
		v.Set("PreSharedKey", string(key))
	}
	page := filepath.Base(r.URL.Path)
	form, _ := url.QueryUnescape(v.Encode())
	f.forms = append(f.forms, page+" "+form)
	if f.ignore {
		return
	}
	if page == schedulePage {
		f.writeSchedule(v)
		return
	}
	radio := &f.Radios[0]
	if strings.HasPrefix(page, "wlan5_") {
		radio = &f.Radios[1]
	}
	switch strings.TrimPrefix(strings.TrimPrefix(page, "wlan5_"), "wlan_") {
	case "general.cgi":
		radio.On = v.Get("wlRadio") == "1"
		radio.Channel, _ = strconv.Atoi(v.Get("Channel"))
		radio.Networks[0].set(v)
	case "moreAP.cgi":
		i, _ := strconv.Atoi(v.Get("CurSSIDIdx"))
		radio.Networks[i].set(v)
	case "wps.cgi":
		radio.WPS = v.Get("UseWPS_Selection") == "1" || v.Get("EnabledWPS") == "1"
		if f.Shared {
			f.Radios[0].WPS, f.Radios[1].WPS = radio.WPS, radio.WPS
		}
	case "MACAuthentication.cgi":
		i, _ := strconv.Atoi(v.Get("wlSsidIdx"))
		n := &radio.Networks[i]
		switch v.Get("wlanWEPFlag") {
		case "1":
			n.Filter, _ = strconv.Atoi(v.Get("wlFltMacMode"))
		case "3":
			n.MACs = append(n.MACs, v.Get("MACAddr"))
		case "4":
			n.MACs = slices.DeleteFunc(n.MACs, func(m string) bool { return m == v.Get("delMAC") })
		}
		if f.Shared {
			for r := range f.Radios {
				for i := range f.Radios[r].Networks {
					f.Radios[r].Networks[i].MACs = slices.Clone(n.MACs)
				}
			}
		}
	case "others.cgi":
		f.Unique = v.Get("EnableUniqueSSID") == "1"
		for name := range radio.Others {
			radio.Others[name] = v.Get(name)
		}
	default:
		t.Errorf("write to %s", page)
	}
}

func (f *fakeWiFi) writeSchedule(v url.Values) {
	if v.Get("activeflag") == "1" {
		f.Schedule = router.WiFiSchedule{Enabled: v.Get("EnableScheduleFlag") == "Yes", Force: v.Get("wlan_force") == "1"}
		return
	}
	t := router.WiFiOffTime{Name: v.Get("rulename"), Enabled: true}
	t.From, _ = router.ParseTimeOfDay(v.Get("starthour") + ":" + v.Get("startminute"))
	t.To, _ = router.ParseTimeOfDay(v.Get("endhour") + ":" + v.Get("endminute"))
	for i, day := range scheduleDays {
		if v.Get(day) == "Yes" {
			t.Days |= 1 << i
		}
	}
	if v.Get("addflag") == "1" {
		f.OffTimes = append(f.OffTimes, t)
		return
	}
	i, _ := strconv.Atoi(v.Get("editnum"))
	t.Enabled = v.Get("rule_active") == "1"
	f.OffTimes[i-1] = t
}

func (n *fakeNetwork) set(v url.Values) {
	first := func(names ...string) string {
		for _, name := range names {
			if v.Has(name) {
				return v.Get(name)
			}
		}
		return ""
	}
	n.SSID, n.Key = v.Get("SSID"), v.Get("PreSharedKey")
	n.On = first("APOn", "WlEnbl", "WlEnable") == "1"
	n.Hidden = first("HideSSID", "EnableHideSsid") == "1"
	n.Isolated = v.Get("Isolation") == "1"
	mode := first("AuthMode", "WpaAuthMode")
	for _, m := range securityModes {
		if mode == m.mode || mode == m.mode5 {
			n.Mode = m.mode
		}
	}
}

func openWiFi(t *testing.T, f *fakeWiFi) *router.Router {
	t.Helper()
	s := newFakeRouter(t)
	s.wifi = f
	return open(t, s)
}

// untested returns a feature for writing although it was never tried on
// hardware.
func untested[W any](t *testing.T) func(w W, err error) W {
	return func(w W, err error) W {
		t.Helper()
		if err != nil && !errors.Is(err, router.ErrUntested) {
			t.Fatal(err)
		}
		return w
	}
}

func contains(err error, text string) bool { return err != nil && strings.Contains(err.Error(), text) }
