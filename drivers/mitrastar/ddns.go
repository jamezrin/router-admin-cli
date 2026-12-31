package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

// ddnsPage is the native page. The operator's lacks IPv6 and the status.
const ddnsPage = "dynamicDNS_InadynV2.cgi"

var ddnsTextRe = regexp.MustCompile("^[^\":&'();`|\\\\ %\\x00-\\x1f\\x7f-\\x{10ffff}]*$")

// ddnsForm is the page and what is needed to read and check it.
type ddnsForm struct {
	router.DynamicDNS
	formState
	interfaces optionTexts
	providers  []string
}

func (d device) ddnsForm(ctx context.Context) (ddnsForm, error) {
	interfaces, err := d.wanInterfaces(ctx)
	if err != nil {
		return ddnsForm{}, err
	}
	p, err := d.page(ctx, ddnsPage)
	if err != nil {
		return ddnsForm{}, err
	}
	f := ddnsForm{formState: p.formState(), interfaces: interfaces}
	for _, o := range p.optionTexts("SERVICE_provider") {
		f.providers = append(f.providers, o.value)
	}
	onOff := map[string]bool{"1": true, "0": false}
	f.DynamicDNS = router.DynamicDNS{
		Enabled:   oneOf(f.formState, "DDNSRadio", onOff),
		IPv6:      oneOf(f.formState, "DDNS_IPv6_Radio", onOff),
		Provider:  f.get("SERVICE_provider"),
		Interface: f.get("DyDNS_InterfaceSelect"),
		Hostname:  f.get("sysDNSHost"),
		Username:  f.get("sysDNSUser"),
	}
	// An interface that is gone keeps the name that the router uses.
	if name, ok := interfaces.text(f.Interface); ok {
		f.Interface = name
	}
	f.Password = readSecret(f.get("sysDNSPassword"), f.Username != "")
	return f, p.err
}

func (d device) ddnsStatus(ctx context.Context) (router.DynamicDNSStatus, error) {
	p, err := d.page(ctx, ddnsPage)
	if err != nil {
		return router.DynamicDNSStatus{}, err
	}
	// The page fills these in with a script, some seconds after it loads.
	value := func(id string) string {
		return clean(p.find(regexp.MustCompile(`str\s*=\s*'([^'\n]*)'\s*;\s*document\.getElementById\("`+id+`"\)`), id))
	}
	s := router.DynamicDNSStatus{
		Result:    value("ResultID"),
		UpdatedAt: value("TimeID"),
		IPv4:      optionalAddr(value("IPID")),
		IPv6:      optionalAddr(value("IPv6ID")),
	}
	return s, p.err
}

// ddnsSetting implements router.Setting.
type ddnsSetting struct{ writer }

func (s ddnsSetting) Get(ctx context.Context) (router.DynamicDNS, error) {
	f, err := s.ddnsForm(ctx)
	return f.DynamicDNS, err
}

func (s ddnsSetting) Limits(ctx context.Context) (any, error) {
	f, err := s.ddnsForm(ctx)
	return router.DynamicDNSLimits{Providers: f.providers, Interfaces: f.interfaces.texts()}, err
}

func (s ddnsSetting) Check(ctx context.Context, e router.Edit[router.DynamicDNS]) error {
	_, err := s.prepare(ctx, e)
	return err
}

func (s ddnsSetting) Apply(ctx context.Context, e router.Edit[router.DynamicDNS]) error {
	form, err := s.prepare(ctx, e)
	if err != nil {
		return err
	}
	return s.post(ctx, "/cgi-bin/"+ddnsPage, form)
}

func (s ddnsSetting) prepare(ctx context.Context, e router.Edit[router.DynamicDNS]) (url.Values, error) {
	if e.Before == nil || e.After == nil {
		return nil, errEmptyEdit
	}
	f, err := s.ddnsForm(ctx)
	if err != nil {
		return nil, err
	}
	if f.DynamicDNS != *e.Before {
		return nil, router.ErrStale
	}
	a := *e.After
	if err := f.check(a); err != nil {
		return nil, err
	}
	iface, ok := f.interfaces.value(a.Interface)
	if !ok {
		iface = f.get("DyDNS_InterfaceSelect") // unchanged, or check would fail
	}
	yesNo := map[bool]string{true: "Yes", false: "No"}
	password, _ := a.Password.Reveal()
	form := url.Values{
		"SaveBtn":          {"SAVE"},
		"Enable_DyDNS":     {yesNo[a.Enabled]},
		"allowIPv6":        {yesNo[a.IPv6]},
		"Enable_IA":        {f.page.jsVar("enableIA")},
		"SERVICE_provider": {a.Provider},
		"sysDNSHost":       {a.Hostname},
		"sysDNSUser":       {a.Username},
		"sysDNSPassword":   {password},
		"sysDNSInterface":  {iface},
	}
	return form, f.page.err
}

// check applies the rules of the page's script. What does not change is only
// checked when turning the service on.
func (f ddnsForm) check(a router.DynamicDNS) error {
	b := f.DynamicDNS
	if off := b; !a.Enabled {
		off.Enabled = false
		if off == a && known(b.Password) {
			return nil
		}
	}
	if a.Provider != b.Provider && !slices.Contains(f.providers, a.Provider) {
		return fmt.Errorf("the provider must be one of: %s", strings.Join(f.providers, ", "))
	}
	if a.Interface != b.Interface && !slices.Contains(f.interfaces.texts(), a.Interface) {
		return fmt.Errorf("the interface must be one of: %s", strings.Join(f.interfaces.texts(), ", "))
	}
	password, shown := a.Password.Reveal()
	if !shown {
		return errors.New("the router does not show the current password, so any change needs it again")
	}
	if a.Enabled && (a.Hostname == "" || a.Username == "" || password == "") {
		return errors.New("dynamic DNS needs a host name, a user and a password")
	}
	if len(a.Hostname) > 63 || len(a.Username) > 31 || len(password) > 31 {
		return errors.New("the host name can have up to 63 characters, and the user and the password up to 31")
	}
	if !ddnsTextRe.MatchString(a.Hostname) || !ddnsTextRe.MatchString(a.Username) {
		return errors.New("the host name and the user cannot have spaces, accents or any of: \" : & ' ( ) ; ` | \\ %")
	}
	if a.Password != b.Password && strings.ContainsFunc(password, func(r rune) bool { return r < ' ' || r > '~' }) {
		return errors.New("the password cannot have accents or control characters")
	}
	return nil
}

func known(s router.Secret) bool {
	_, ok := s.Reveal()
	return ok
}
