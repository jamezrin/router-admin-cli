package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"

	"github.com/PuerkitoBio/goquery"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	parentalPage    = "controlparental.cgi"
	parentalAddPage = "controlparental_add.cgi"
	maxParentalName = 17
)

var (
	parentalMaxRe   = regexp.MustCompile(`maxCount\s*=\s*parseInt\("(\d+)"`)
	parentalCountRe = regexp.MustCompile(`currentCount\s*=\s*parseInt\("(\d+)"`)
	parentalFreeRe  = regexp.MustCompile(`emptyObjIA\s*=\s*parseInt\("(\d+)"`)
	parentalIDRe    = regexp.MustCompile(`removeEntry\(\D*(\d+)\D*\)`)

	parentalDays = []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
)

// parentalTable reads the rules and how many there may be. No page with rules
// was seen while writing this, so anything unexpected in a row is an error.
func (d device) parentalTable(ctx context.Context) (rules []router.ParentalRule, max int, err error) {
	p, err := d.page(ctx, parentalPage)
	if err != nil {
		return nil, 0, err
	}
	max = p.atoi("maximum number of rules", p.find(parentalMaxRe, "maximum number of rules"))
	count := p.atoi("number of rules", p.find(parentalCountRe, "number of rules"))
	rows := p.doc.Find(`form[name="controlparental"] table tr`)
	if rows.Length() == 0 {
		p.fail("parental control table not found")
	}
	if p.err != nil {
		return nil, 0, p.err
	}
	rows.Slice(1, goquery.ToEnd).Each(func(_ int, row *goquery.Selection) { rules = append(rules, p.parentalRule(row)) })
	if p.err == nil && len(rules) != count {
		p.fail("read %d parental control rules out of %d", len(rules), count)
	}
	return rules, max, p.err
}

// parentalRule reads name, MAC, a cell per day, start, stop and a box to remove
// the rule, whose handler has its id.
func (p *page) parentalRule(row *goquery.Selection) router.ParentalRule {
	cells := row.ChildrenFiltered("td").Map(func(_ int, c *goquery.Selection) string { return clean(c.Text()) })
	if len(cells) != 12 {
		p.fail("parental control rule has %d fields instead of 12", len(cells))
		return router.ParentalRule{}
	}
	html, _ := row.Html()
	id := parentalIDRe.FindStringSubmatch(html)
	if id == nil {
		p.fail("parental control rule has no id")
		return router.ParentalRule{}
	}
	r := router.ParentalRule{ID: id[1], Name: cells[0], MAC: mac(cells[1])}
	for i, s := range cells[2:9] {
		switch s {
		case "x", "X", "Yes":
			r.Days |= router.Monday << i
		case "", "-", "No":
		default:
			p.fail("unknown value %q for %s in parental control", s, parentalDays[i])
		}
	}
	for i, t := range []*router.TimeOfDay{&r.From, &r.To} {
		var err error
		if *t, err = router.ParseTimeOfDay(cells[9+i]); err != nil {
			p.fail("parental control: %v", err)
		}
	}
	return r
}

// parentalEditor implements router.Editor.
type parentalEditor struct{ writer }

var _ router.Impacter[router.Edit[router.ParentalRule]] = parentalEditor{}

func (l parentalEditor) Limits(ctx context.Context) (any, error) {
	_, max, err := l.parentalTable(ctx)
	return router.ListLimits{MaxItems: max}, err
}

func (l parentalEditor) List(ctx context.Context) ([]router.ParentalRule, error) {
	rules, _, err := l.parentalTable(ctx)
	return rules, err
}

func (l parentalEditor) Check(ctx context.Context, e router.Edit[router.ParentalRule]) error {
	_, _, err := l.prepare(ctx, e)
	return err
}

// Impact notices rules for the computer that is asking.
func (l parentalEditor) Impact(ctx context.Context, e router.Edit[router.ParentalRule]) (router.Impact, error) {
	if e.After == nil {
		return router.Impact{}, nil
	}
	p, err := l.page(ctx, parentalAddPage)
	if err != nil {
		return router.Impact{}, err
	}
	if own := mac(p.input("pcMac")); p.err != nil || own != e.After.MAC {
		return router.Impact{}, p.err
	}
	return router.Impact{Warning: "the rule blocks this computer", Lockout: true}, nil
}

func (l parentalEditor) Apply(ctx context.Context, e router.Edit[router.ParentalRule]) error {
	page, form, err := l.prepare(ctx, e)
	if err != nil {
		return err
	}
	return l.post(ctx, "/cgi-bin/"+page, form)
}

// prepare reads the current rules, checks e against them and returns the form
// that writes it, and the page that takes it.
func (l parentalEditor) prepare(ctx context.Context, e router.Edit[router.ParentalRule]) (string, url.Values, error) {
	rules, max, err := l.parentalTable(ctx)
	if err != nil {
		return "", nil, err
	}
	if e.Before == nil && e.After == nil {
		return "", nil, errEmptyEdit
	}
	if e.Before != nil && !slices.Contains(rules, *e.Before) {
		return "", nil, router.ErrStale
	}
	if e.After == nil {
		return parentalPage, url.Values{"delFlag": {"1"}, "rm_lst": {e.Before.ID + ","}}, nil
	}
	if e.Before != nil {
		return "", nil, errors.New("this router cannot change a rule: remove it and add another")
	}
	a := *e.After
	if err := checkParentalRule(a); err != nil {
		return "", nil, err
	}
	if len(rules) >= max {
		return "", nil, fmt.Errorf("the router already has %d parental control rules, its maximum", max)
	}

	p, err := l.page(ctx, parentalAddPage)
	if err != nil {
		return "", nil, err
	}
	free := p.atoi("free position", p.find(parentalFreeRe, "free position"))
	form := url.Values{
		"Addflag":             {"1"},
		"PCPenableck":         {"Enable"},
		"CAEntry":             {strconv.Itoa(free - 1)},
		"serviceAction":       {p.input("serviceAction")},
		"pcpname":             {a.Name},
		"userselect":          {"1"}, // the address is in UserCustom
		"UserCustom":          {a.MAC},
		"FWRCfg_Start_hour":   {strconv.Itoa(a.From.Hour())},
		"FWRCfg_Start_minute": {strconv.Itoa(a.From.Minute())},
		"FWRCfg_End_hour":     {strconv.Itoa(a.To.Hour())},
		"FWRCfg_End_minute":   {strconv.Itoa(a.To.Minute())},
	}
	for i, day := range parentalDays {
		form.Set("FWRCfg_"+day+"_H", yesOrNo(a.Days.Has(router.Monday<<i)))
	}
	return parentalAddPage, form, p.err
}

// checkParentalRule is stricter than the router's page, which accepts rules
// that never apply and names that would break its table.
func checkParentalRule(r router.ParentalRule) error {
	if len(r.Name) > maxParentalName || !ruleNameRe.MatchString(r.Name) {
		return fmt.Errorf("the name must have 1 to %d letters, digits, spaces, dots, dashes or underscores, and start and end with a letter or digit", maxParentalName)
	}
	if err := checkDeviceMAC(r.MAC); err != nil {
		return err
	}
	if r.Days == 0 {
		return errors.New("the rule needs at least one day")
	}
	if r.To < r.From {
		return fmt.Errorf("this router has no rules that go past midnight: add one from %s to 23:59, and another from 00:00 to %s for the days after", r.From, r.To)
	}
	if r.To == r.From {
		return errors.New("the rule must end after it starts")
	}
	return nil
}
