package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	phonePage     = "phone.cgi"
	speedDialPage = "callRule.cgi"
	speedDialKeys = 10
)

// phoneRegions are in the order of the options of the page, with the code that
// its script sends for each.
var phoneRegions = []struct{ name, code string }{
	{"BR", "44"}, {"CL", "45"}, {"ES", "19"}, {"CO", "46"}, {"PE", "47"}, {"AR", "43"},
}

// callServices are in the order of the options of the page.
var callServices = []router.CallService{router.CallServiceEurope, router.CallServiceUSA}

func (d device) phone(ctx context.Context) (router.PhoneSettings, error) {
	p, err := d.page(ctx, phonePage)
	if err != nil {
		return router.PhoneSettings{}, err
	}
	var s router.PhoneSettings
	if i := p.atoi("region", p.option("Region_Setting")); i >= 0 && i < len(phoneRegions) {
		s.Region = phoneRegions[i].name
	}
	if s.Region != p.input("Region_Setting_data") {
		p.fail("unknown region")
	}
	if i := p.atoi("call service", p.option("Call_Service_Mode")); i >= 0 && i < len(callServices) {
		s.CallService = callServices[i]
	} else {
		p.fail("unknown call service")
	}
	return s, p.err
}

// phoneSetting implements router.Setting.
type phoneSetting struct{ writer }

func (s phoneSetting) Get(ctx context.Context) (router.PhoneSettings, error) { return s.phone(ctx) }

func (s phoneSetting) Check(ctx context.Context, e router.Edit[router.PhoneSettings]) error {
	if err := checkSetting(ctx, s, e); err != nil {
		return err
	}
	b, a := *e.Before, *e.After
	if regionIndex(a.Region) < 0 {
		names := make([]string, len(phoneRegions))
		for i, r := range phoneRegions {
			names[i] = r.name
		}
		return fmt.Errorf("unknown region %q: use %s", a.Region, strings.Join(names, ", "))
	}
	if !slices.Contains(callServices, a.CallService) {
		return fmt.Errorf("unknown call service %q", a.CallService)
	}
	if b.Region != a.Region && b.CallService != a.CallService {
		return errors.New("the router cannot change the region and the call service at once")
	}
	return nil
}

func (s phoneSetting) Apply(ctx context.Context, e router.Edit[router.PhoneSettings]) error {
	if err := s.Check(ctx, e); err != nil {
		return err
	}
	form := url.Values{
		"ismodify":          {"1"},
		"Call_Service_data": {strconv.Itoa(slices.Index(callServices, e.After.CallService))},
	}
	if e.Before.Region != e.After.Region {
		form = url.Values{
			"Region_Setting_data": {e.After.Region},
			"Country_code":        {phoneRegions[regionIndex(e.After.Region)].code},
			"rebootFlag":          {"1"},
			"RestartBtn":          {"RESTART"},
		}
	}
	return s.post(ctx, "/cgi-bin/"+phonePage, form)
}

func regionIndex(name string) int {
	return slices.IndexFunc(phoneRegions, func(r struct{ name, code string }) bool { return r.name == name })
}

var _ router.Impacter[router.Edit[router.PhoneSettings]] = phoneSetting{}

// Impact implements router.Impacter. The panel gives the router a minute to
// restart.
func (s phoneSetting) Impact(_ context.Context, e router.Edit[router.PhoneSettings]) (router.Impact, error) {
	if e.Before.Region == e.After.Region {
		return router.Impact{}, nil
	}
	return router.Impact{
		Warning:   "the router restarts, which cuts the Internet and the phone for some minutes",
		Reconnect: &router.Reconnect{Delay: 30 * time.Second, Timeout: 5 * time.Minute},
	}, nil
}

// speedDials reads the page and returns the keys in use.
func (d device) speedDials(ctx context.Context) (*page, []router.SpeedDial, error) {
	p, err := d.page(ctx, speedDialPage)
	if err != nil {
		return nil, nil, err
	}
	var out []router.SpeedDial
	for i := range speedDialKeys {
		s := router.SpeedDial{Key: i + 1, Number: p.input(numberField(i + 1)), Name: p.input(nameField(i + 1))}
		if s.Number != "" || s.Name != "" {
			out = append(out, s)
		}
	}
	return p, out, p.err
}

func numberField(key int) string { return "pborignum" + strconv.Itoa(key) }
func nameField(key int) string   { return "pbname" + strconv.Itoa(key) }

// speedDialEditor implements router.Editor.
type speedDialEditor struct{ writer }

func (s speedDialEditor) Limits(context.Context) (any, error) {
	return router.ListLimits{MaxItems: speedDialKeys}, nil
}

func (s speedDialEditor) List(ctx context.Context) ([]router.SpeedDial, error) {
	_, out, err := s.speedDials(ctx)
	return out, err
}

func (s speedDialEditor) Check(ctx context.Context, e router.Edit[router.SpeedDial]) error {
	_, err := s.prepare(ctx, e)
	return err
}

func (s speedDialEditor) Apply(ctx context.Context, e router.Edit[router.SpeedDial]) error {
	form, err := s.prepare(ctx, e)
	if err != nil {
		return err
	}
	return s.post(ctx, "/cgi-bin/"+speedDialPage, form)
}

// prepare checks e against the current keys and returns the form that writes
// it, which always has all of them.
func (s speedDialEditor) prepare(ctx context.Context, e router.Edit[router.SpeedDial]) (url.Values, error) {
	if e.Before == nil && e.After == nil {
		return nil, errEmptyEdit
	}
	p, now, err := s.speedDials(ctx)
	if err != nil {
		return nil, err
	}
	if e.Before != nil && !slices.Contains(now, *e.Before) {
		return nil, router.ErrStale
	}
	form := url.Values{"ismodify": {"1"}}
	for i := range speedDialKeys {
		form.Set(numberField(i+1), p.input(numberField(i+1)))
		form.Set(nameField(i+1), p.input(nameField(i+1)))
	}
	if e.Before != nil {
		form.Set(numberField(e.Before.Key), "")
		form.Set(nameField(e.Before.Key), "")
	}
	if e.After == nil {
		return form, nil
	}
	a := *e.After
	if err := checkSpeedDial(a); err != nil {
		return nil, err
	}
	if form.Get(numberField(a.Key))+form.Get(nameField(a.Key)) != "" {
		return nil, fmt.Errorf("key %d is already used", a.Key)
	}
	form.Set(numberField(a.Key), a.Number)
	form.Set(nameField(a.Key), a.Name)
	return form, nil
}

func checkSpeedDial(s router.SpeedDial) error {
	if s.Key < 1 || s.Key > speedDialKeys {
		return fmt.Errorf("the key must be from 1 to %d", speedDialKeys)
	}
	if s.Number == "" || len(s.Number) > 15 || strings.Trim(s.Number, "0123456789*#+") != "" {
		return errors.New("the number must have 1 to 15 digits, * # or +")
	}
	if len(s.Name) > 31 {
		return errors.New("the name can have up to 31 characters")
	}
	return nil
}
