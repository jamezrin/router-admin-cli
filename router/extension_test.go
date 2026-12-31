package router

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"
)

type color string

type everything struct {
	ID    string       `json:"id"`
	Name  string       `json:"name" help:"what to call it"`
	Color color        `json:"color" enum:"red,blue"`
	On    bool         `json:"on"`
	Small int8         `json:"small"`
	Port  uint16       `json:"port"`
	Ratio float64      `json:"ratio"`
	Lease Duration     `json:"lease"`
	Addr  netip.Addr   `json:"addr"`
	Net   netip.Prefix `json:"net"`
	DNS   []netip.Addr `json:"dns"`
	Tags  []color      `json:"tags" enum:"red,blue"`
	Key   Secret       `json:"key"`
}

func TestFields(t *testing.T) {
	fields, err := Fields(everything{})
	if err != nil {
		t.Fatal(err)
	}
	var v everything
	for name, tc := range map[string]struct{ text, bad, kind, print string }{
		"name":  {"x", "", "text", "x"},
		"color": {"red", "green", "text", "red"},
		"on":    {"on", "maybe", "yes or no", "yes"},
		"small": {"-3", "300", "number", "-3"},
		"port":  {"443", "70000", "number", "443"},
		"ratio": {"1.5", "x", "decimal number", "1.5"},
		"lease": {"12h", "12", "duration", "12h0m0s"},
		"addr":  {"192.168.1.2", "300.1.1.1", "address", "192.168.1.2"},
		"net":   {"10.0.0.0/8", "10.0.0.0", "network", "10.0.0.0/8"},
		"dns":   {"1.1.1.1, 9.9.9.9", "1.1.1.1,x", "address list", "1.1.1.1,9.9.9.9"},
		"tags":  {"red,blue", "red,green", "text list", "red,blue"},
		"key":   {"hunter2", "", "secret", redacted},
	} {
		var f Field
		for _, x := range fields {
			if x.Name == name {
				f = x
			}
		}
		if err := f.Set(&v, tc.text); err != nil || f.Text(v) != tc.print || f.Type != tc.kind {
			t.Errorf("%s: got %q, %q, %v", name, f.Text(v), f.Type, err)
		}
		if tc.bad != "" {
			if err := f.Set(&v, tc.bad); err == nil || !strings.HasPrefix(err.Error(), name+": ") {
				t.Errorf("%s: got %v for %q", name, err, tc.bad)
			}
		}
	}
	if fields[0].Set(&v, "1") == nil || !fields[0].Assigned || fields[1].Help != "what to call it" {
		t.Errorf("got %+v", fields[:2])
	}
	if b, _ := json.Marshal(v); !strings.Contains(string(b), `"lease":"12h0m0s"`) || strings.Contains(string(b), "hunter2") {
		t.Errorf("JSON is %s", b)
	}
	for _, bad := range []any{nil, 3, struct{ M map[string]int }{}, struct{ D time.Duration }{}, struct{ S []Secret }{}, struct{ x int }{}} {
		if _, err := Fields(bad); err == nil {
			t.Errorf("%T: no error", bad)
		}
	}
}

// gauge is a setting whose changes are untested.
type gauge struct{ v everything }

func (g *gauge) Get(context.Context) (everything, error) { return g.v, nil }

func (g *gauge) Check(_ context.Context, e Edit[everything]) error {
	if e.After.Port == 0 {
		return errors.New("no port")
	}
	return nil
}

func (g *gauge) Apply(_ context.Context, e Edit[everything]) error { g.v = *e.After; return nil }

func (*gauge) Tested() bool { return false }

func (*gauge) Limits(context.Context) (any, error) { return ListLimits{MaxItems: 3}, nil }

type ping struct{}

func (ping) Harmless() {}

func (ping) Check(_ context.Context, in entry) error { return nil }

func (ping) Run(_ context.Context, in entry, emit func(int)) error {
	emit(1)
	emit(2)
	return nil
}

func TestExtension(t *testing.T) {
	ctx, g := t.Context(), &gauge{}
	x := ExtendSetting("gauge", "A gauge", g)
	if err := x.Changeable(); !errors.Is(err, ErrUntested) || !errors.Is(err, ErrReadOnly) {
		t.Errorf("got %v, want ErrUntested", err)
	}
	now, err := x.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	after := x.Copy(now[0])
	if _, err := x.Plan(ctx, Edit[any]{Before: &now[0], After: &after}); err != nil {
		t.Errorf("no change: %v", err)
	}
	after.(*everything).DNS = []netip.Addr{netip.MustParseAddr("1.1.1.1")}
	if _, err := x.Plan(ctx, Edit[any]{Before: &now[0], After: &after}); err == nil || err.Error() != "no port" {
		t.Errorf("got %v from Check", err)
	}
	after.(*everything).Port = 1
	c, err := x.Plan(ctx, Edit[any]{Before: &now[0], After: &after})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Do(ctx); err != nil || g.v.Port != 1 {
		t.Errorf("got %v, %+v", err, g.v)
	}

	var other any = 3
	for _, e := range []Edit[any]{{}, {After: &after}, {Before: &other, After: &after}} {
		if _, err := x.Plan(ctx, e); err == nil {
			t.Errorf("planned %+v", e)
		}
	}
	read := ExtendReader("gauge", "", g)
	if _, err := read.Plan(ctx, Edit[any]{}); !errors.Is(err, ErrReadOnly) || !errors.Is(read.Changeable(), ErrReadOnly) || errors.Is(read.Changeable(), ErrUntested) {
		t.Errorf("got %v, want ErrReadOnly", err)
	}

	p := ExtendAction("ping", "", ping{})
	var got []any
	c, err = p.PlanRun(ctx, p.New(), func(v any) { got = append(got, v) })
	if err != nil || !c.Harmless {
		t.Fatalf("got %+v, %v", c, err)
	}
	if err := c.Do(ctx); err != nil || !reflect.DeepEqual(got, []any{1, 2}) {
		t.Errorf("got %v, %v", got, err)
	}
	defer func() {
		if recover() == nil {
			t.Error("accepted a type without fields")
		}
	}()
	ExtendReader("bad", "", ReaderFunc[int](nil))
}

func TestFeatures(t *testing.T) {
	r := &Router{}
	names := map[string]bool{}
	for _, s := range Features(r) {
		if s.Access != AccessNone || names[s.Name] {
			t.Errorf("got %+v", s)
		}
		names[s.Name] = true
	}
	// Every field of an area has a tag.
	fields := 0
	for f := range reflect.TypeFor[Router]().Fields() {
		if f.Type.Kind() == reflect.Struct {
			fields += f.Type.NumField()
		}
	}
	if fields != len(names) {
		t.Errorf("%d features have a name, out of %d", len(names), fields)
	}

	r.Network.LAN = ReaderFunc[LAN](nil)
	r.Extensions = []Extension{
		ExtendSetting("gauge", "A gauge", &gauge{}), ExtendReader("reading", "", &gauge{}),
		ExtendEditor("box", "", &box{}), ExtendAction("ping", "", ping{}),
	}
	got := map[string]Support{}
	for _, s := range Features(r) {
		got[s.Name] = s
	}
	for name, want := range map[string]Support{
		"lan":           {Access: AccessRead},
		"wan":           {Access: AccessNone},
		"extra gauge":   {Access: AccessReadWrite, Untested: true},
		"extra reading": {Access: AccessRead},
		"extra box":     {Access: AccessReadWrite},
		"extra ping":    {Access: AccessRun},
	} {
		if g := got[name]; g.Access != want.Access || g.Untested != want.Untested {
			t.Errorf("%s: got %+v, want %+v", name, g, want)
		}
	}
	if l, err := got["extra gauge"].Limits(t.Context()); err != nil || l != (ListLimits{MaxItems: 3}) {
		t.Errorf("limits are %v, %v", l, err)
	}
}
