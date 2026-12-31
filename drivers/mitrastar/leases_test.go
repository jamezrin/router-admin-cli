package mitrastar

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

var (
	nas     = router.StaticLease{ID: "1", MAC: "02:00:00:00:00:aa", IP: ip("192.168.1.40"), Enabled: true}
	printer = router.StaticLease{ID: "2", MAC: "02:00:00:00:00:bb", IP: ip("192.168.1.41")}
	camera  = router.StaticLease{MAC: "02:00:00:00:00:cc", IP: ip("192.168.1.133"), Enabled: true}
)

func lease(l router.StaticLease, change func(*router.StaticLease)) *router.StaticLease {
	change(&l)
	return &l
}

// fakeLeases stores static leases like the router, whose ids are positions.
type fakeLeases struct {
	rows   []router.StaticLease
	on     bool
	ignore bool // accept writes without applying them
	forms  []string
}

func newFakeLeases() *fakeLeases { return &fakeLeases{rows: []router.StaticLease{nas, printer}} }

func (f *fakeLeases) serves(path string) bool {
	return path == "/cgi-bin/"+leasesPage || path == "/cgi-bin/"+leaseListPage
}

func (f *fakeLeases) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost:
		f.write(r)
	case strings.HasSuffix(r.URL.Path, leaseListPage):
		fmt.Fprint(w, f.table())
	default:
		checked := ""
		if f.on {
			checked = "checked"
		}
		fmt.Fprintf(w, `<input type="checkbox" id="staticCheckbox" %s>`, checked)
	}
}

func (f *fakeLeases) write(r *http.Request) {
	_ = r.ParseForm()
	f.forms = append(f.forms, r.PostForm.Encode())
	if f.ignore {
		return
	}
	v := r.PostForm.Get
	if s := v("staticDhcpEnable"); s != "" {
		f.on = s == "1"
		return
	}
	if n, err := strconv.Atoi(v("delnum")); err == nil {
		f.rows = slices.Delete(f.rows, n-1, n)
		return
	}
	row := router.StaticLease{MAC: v("MACAddr"), IP: ip(v("IpAddr")), Enabled: v("active") == "1"}
	if v("editFlag") == "1" {
		n, _ := strconv.Atoi(v("editNum"))
		f.rows[n-1] = row
	} else if v("addFlag") == "1" {
		f.rows = append(f.rows, row)
	}
}

func (f *fakeLeases) table() string {
	var b strings.Builder
	b.WriteString(`<table><tr><td></td><td><span id="StaticDHCP_Status_text"></span></td><td><span id="StaticDHCP_MACAddr_text"></span></td></tr>`)
	for i, l := range f.rows {
		icon := "off"
		if l.Enabled {
			icon = "on"
		}
		fmt.Fprintf(&b, `<tr><td>%[1]d</td><td><img id="StaticDHCP_Status_icon_%[1]d" src="/html/images/i_active_%[2]s.gif"></td>`+
			`<td id="StaticDHCP_MACAddr_value_%[1]d">%[3]s</td><td id="StaticDHCP_IPAddr_value_%[1]d">%[4]s</td></tr>`,
			i+1, icon, strings.ToUpper(l.MAC), l.IP)
	}
	return b.String() + "</table>"
}

func openLeases(t *testing.T, f *fakeLeases) *router.Router {
	t.Helper()
	s := newFakeRouter(t, "s3cret")
	s.leases = f
	r, err := Driver{}.Open(t.Context(), s.URL, router.Credentials{Password: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func leaseEditorOf(t *testing.T, f *fakeLeases) router.Editor[router.StaticLease] {
	t.Helper()
	ed, err := router.Editable(openLeases(t, f).Network.Leases)
	if err != nil {
		t.Fatal(err)
	}
	return ed
}

type leaseEdit = router.Edit[router.StaticLease]

func TestLeases(t *testing.T) {
	if got := list(t, saved(t, nil).Network.Leases); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
	table := newFakeLeases().table()
	read := func(page string) router.Lister[router.StaticLease] {
		return saved(t, map[string]string{leaseListPage: page}).Network.Leases
	}
	equal(t, list(t, read(table)), []router.StaticLease{nas, printer})
	if got, err := read(strings.Replace(table, "MACAddr_value_2", "renamed", 1)).List(t.Context()); err == nil {
		t.Errorf("got %v for a table with an unreadable row, want an error", got)
	}
	r := saved(t, nil)
	if _, err := router.Editable(r.Network.Leases); !errors.Is(err, router.ErrReadOnly) {
		t.Errorf("leases: got %v, want ErrReadOnly without a way to write", err)
	}
	if _, err := router.Changeable(r.Network.StaticDHCP); !errors.Is(err, router.ErrReadOnly) {
		t.Errorf("switch: got %v, want ErrReadOnly without a way to write", err)
	}
}

func TestSaveLeases(t *testing.T) {
	added := *lease(camera, func(l *router.StaticLease) { l.ID = "3" })
	moved := *lease(nas, func(l *router.StaticLease) { l.IP = ip("192.168.1.50"); l.Enabled = false })
	for name, tc := range map[string]struct {
		edit leaseEdit
		want []router.StaticLease
		form string
	}{
		"add": {leaseEdit{After: &camera}, []router.StaticLease{nas, printer, added},
			"IpAddr=192.168.1.133&MACAddr=02%3A00%3A00%3A00%3A00%3ACC&active=1&addFlag=1&delnum=NULL&editFlag=0&editNum=&emptyEntry=21"},
		"replace": {leaseEdit{Before: &nas, After: &moved}, []router.StaticLease{moved, printer},
			"IpAddr=192.168.1.50&MACAddr=02%3A00%3A00%3A00%3A00%3AAA&active=0&addFlag=0&delnum=NULL&editFlag=1&editNum=1"},
		"remove": {leaseEdit{Before: &nas}, []router.StaticLease{*lease(printer, func(l *router.StaticLease) { l.ID = "1" })},
			"addFlag=0&delnum=1&editFlag=0"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeLeases()
			ed := leaseEditorOf(t, f)
			if err := router.Save(t.Context(), ed, tc.edit); err != nil {
				t.Fatal(err)
			}
			equal(t, list(t, ed), tc.want)
			equal(t, f.forms, []string{tc.form})
		})
	}
}

func TestRefusedLeasesWriteNothing(t *testing.T) {
	add := func(change func(*router.StaticLease)) leaseEdit { return leaseEdit{After: lease(camera, change)} }
	for name, tc := range map[string]struct {
		edit leaseEdit
		want string
	}{
		"empty":            {leaseEdit{}, "empty edit"},
		"stale":            {leaseEdit{Before: lease(nas, func(l *router.StaticLease) { l.IP = ip("192.168.1.60") })}, router.ErrStale.Error()},
		"bad mac":          {add(func(l *router.StaticLease) { l.MAC = "nope" }), "not a MAC"},
		"long mac":         {add(func(l *router.StaticLease) { l.MAC = "02:00:00:00:00:00:00:01" }), "not a MAC"},
		"multicast mac":    {add(func(l *router.StaticLease) { l.MAC = "01:00:5e:00:00:01" }), "single device"},
		"zero mac":         {add(func(l *router.StaticLease) { l.MAC = "00:00:00:00:00:00" }), "single device"},
		"used mac":         {add(func(l *router.StaticLease) { l.MAC = nas.MAC }), "already has a lease"},
		"used ip":          {add(func(l *router.StaticLease) { l.IP = nas.IP }), "already reserved"},
		"below pool":       {add(func(l *router.StaticLease) { l.IP = ip("192.168.1.32") }), "DHCP range, 192.168.1.33 - 192.168.1.133"},
		"above pool":       {add(func(l *router.StaticLease) { l.IP = ip("192.168.1.134") }), "DHCP range"},
		"ipv6":             {add(func(l *router.StaticLease) { l.IP = ip("fe80::1") }), "DHCP range"},
		"clash on replace": {leaseEdit{Before: &nas, After: lease(nas, func(l *router.StaticLease) { l.IP = printer.IP })}, "already reserved"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeLeases()
			err := router.Save(t.Context(), leaseEditorOf(t, f), tc.edit)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want %q", err, tc.want)
			}
			if len(f.forms) != 0 {
				t.Errorf("wrote %v", f.forms)
			}
		})
	}
}

func TestFullLeaseTable(t *testing.T) {
	f := &fakeLeases{}
	for i := range maxLeases {
		f.rows = append(f.rows, router.StaticLease{MAC: fmt.Sprintf("02:00:00:00:01:%02x", i), IP: ip(fmt.Sprintf("192.168.1.%d", 60+i))})
	}
	ed := leaseEditorOf(t, f)
	err := router.Save(t.Context(), ed, leaseEdit{After: &camera})
	if err == nil || !strings.Contains(err.Error(), "maximum") || len(f.forms) != 0 {
		t.Errorf("got %v after %d writes", err, len(f.forms))
	}
	// A full table can still be edited.
	last := list(t, ed)[maxLeases-1]
	if err := router.Save(t.Context(), ed, leaseEdit{Before: &last, After: lease(last, func(l *router.StaticLease) { l.Enabled = true })}); err != nil {
		t.Error(err)
	}
}

func TestStaticDHCPSwitch(t *testing.T) {
	off, on := router.StaticDHCP{}, router.StaticDHCP{Enabled: true}
	f := newFakeLeases()
	s, err := router.Changeable(openLeases(t, f).Network.StaticDHCP)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, get[router.StaticDHCP](t, s), off)
	if err := router.SaveSetting(t.Context(), s, router.Edit[router.StaticDHCP]{Before: &on, After: &off}); !errors.Is(err, router.ErrStale) {
		t.Errorf("got %v, want ErrStale", err)
	}
	if err := router.SaveSetting(t.Context(), s, router.Edit[router.StaticDHCP]{Before: &off, After: &on}); err != nil {
		t.Fatal(err)
	}
	equal(t, get[router.StaticDHCP](t, s), on)
	equal(t, f.forms, []string{"delnum=NULL&staticDhcpEnable=1"})
}

func TestIgnoredLeaseWritesAreNoticed(t *testing.T) {
	t.Parallel()
	off, on := router.StaticDHCP{}, router.StaticDHCP{Enabled: true}
	for name, save := range map[string]func(*testing.T, *router.Router) error{
		"lease": func(t *testing.T, r *router.Router) error {
			return router.Save(t.Context(), r.Network.Leases.(router.Editor[router.StaticLease]), leaseEdit{After: &camera})
		},
		"switch": func(t *testing.T, r *router.Router) error {
			return router.SaveSetting(t.Context(), r.Network.StaticDHCP.(router.Setting[router.StaticDHCP]), router.Edit[router.StaticDHCP]{Before: &off, After: &on})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeLeases()
			f.ignore = true
			if err := save(t, openLeases(t, f)); !errors.Is(err, router.ErrUnverified) {
				t.Errorf("got %v, want ErrUnverified", err)
			}
			if len(f.forms) != 1 {
				t.Errorf("wrote %d times, want 1", len(f.forms))
			}
		})
	}
}
