package router

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type entry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Key  Secret `json:"key"`
}

func (e entry) WithoutID() entry { e.ID = ""; return e }

// box is an editable list that can go away after a write.
type box struct {
	items    []entry
	impact   Impact
	ignore   bool
	mute     bool          // apply the write but lose the answer
	down     time.Duration // how long it is away after a write
	badLogin bool

	writes, logins int
	back           time.Time // when it answers again
	open           bool
	addr           netip.Addr
}

func (b *box) List(context.Context) ([]entry, error) {
	if !b.open {
		return nil, errors.New("no session")
	}
	out := slices.Clone(b.items)
	for i := range out {
		out[i].ID = string(rune('0' + i))
		if out[i].Key != (Secret{}) {
			out[i].Key = HiddenSecret()
		}
	}
	return out, nil
}

func (b *box) Check(context.Context, Edit[entry]) error { return nil }

func (b *box) Apply(_ context.Context, e Edit[entry]) error {
	b.writes++
	if !b.ignore {
		at := len(b.items)
		if e.Before != nil {
			at = slices.IndexFunc(b.items, func(x entry) bool { return x.Name == e.Before.Name })
			b.items = slices.Delete(b.items, at, at+1)
		}
		if e.After != nil {
			b.items = slices.Insert(b.items, at, *e.After)
		}
	}
	if b.down > 0 {
		b.back, b.open = time.Now().Add(b.down), false
	}
	if b.mute {
		return ErrInterrupted
	}
	return nil
}

func (b *box) Impact(context.Context, Edit[entry]) (Impact, error) { return b.impact, nil }

func (b *box) Reopen(_ context.Context, addr netip.Addr) error {
	if time.Now().Before(b.back) {
		return errors.New("connection refused")
	}
	b.logins++
	if b.badLogin {
		return ErrBadPassword
	}
	b.open, b.addr = true, addr
	return nil
}

func TestSaveWithImpact(t *testing.T) {
	again := Impact{Reconnect: &Reconnect{}}
	moved := Impact{Reconnect: &Reconnect{Address: netip.MustParseAddr("192.168.2.1")}}
	for name, tc := range map[string]struct {
		box      box
		err      error
		logins   int
		min, max time.Duration
	}{
		"only a warning":       {box{impact: Impact{Warning: "phone is cut", Lockout: true}}, nil, 0, 0, 0},
		"answer lost":          {box{mute: true}, nil, 0, 0, 0},
		"answer lost, ignored": {box{mute: true, ignore: true}, ErrInterrupted, 0, 7 * time.Second, 7 * time.Second},
		"slow, ignored":        {box{impact: Impact{Settle: time.Minute}, ignore: true}, ErrUnverified, 0, time.Minute, 65 * time.Second},
		"restarts":             {box{impact: again, down: time.Minute, mute: true}, nil, 1, time.Minute, 70 * time.Second},
		"moves":                {box{impact: moved, down: time.Minute}, nil, 1, time.Minute, 70 * time.Second},
		"ignored":              {box{impact: again, down: time.Minute, ignore: true}, ErrUnverified, 1, 2 * time.Minute, 4 * time.Minute},
		"never comes back":     {box{impact: again, down: time.Hour}, ErrDisconnected, 0, 2 * time.Minute, 4 * time.Minute},
		"longer timeout":       {box{impact: Impact{Reconnect: &Reconnect{Timeout: time.Hour}}, down: 50 * time.Minute}, nil, 1, 50 * time.Minute, 51 * time.Minute},
		"password rejected":    {box{impact: again, down: time.Minute, badLogin: true}, ErrBadPassword, 1, time.Minute, 70 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b, start := tc.box, time.Now()
				b.open = true
				// The deadline of the caller does not stop a write.
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				err := Save(ctx, &b, Edit[entry]{After: &entry{Name: "x"}})
				if !errors.Is(err, tc.err) {
					t.Errorf("got %v, want %v", err, tc.err)
				}
				if b.writes != 1 || b.logins != tc.logins {
					t.Errorf("%d writes and %d logins, want 1 and %d", b.writes, b.logins, tc.logins)
				}
				if took := time.Since(start); took < tc.min || took > tc.max {
					t.Errorf("took %v, want %v to %v", took, tc.min, tc.max)
				}
				if r := tc.box.impact.Reconnect; err == nil && r != nil && b.addr != r.Address {
					t.Errorf("logged in at %v", b.addr)
				}
			})
		})
	}
}

func TestInterruptedWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &box{open: true, impact: Impact{Reconnect: &Reconnect{}}, down: time.Hour}
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(20*time.Second, cancel)
		start := time.Now()
		err := Save(ctx, b, Edit[entry]{After: &entry{Name: "x"}})
		if !errors.Is(err, ErrDisconnected) || !errors.Is(err, context.Canceled) || time.Since(start) != 20*time.Second {
			t.Errorf("got %v after %v", err, time.Since(start))
		}
	})
}

// tentative undoes changes that are not confirmed.
type tentative struct {
	*box
	confirms int
	fail     error
}

func (b *tentative) Confirm(context.Context) error { b.confirms++; return b.fail }

func TestConfirm(t *testing.T) {
	lost := errors.New("lost")
	for name, tc := range map[string]struct {
		box      box
		fail     error
		err      error
		confirms int
	}{
		"verified":        {box{impact: Impact{Reverts: true}}, nil, nil, 1},
		"answer lost":     {box{impact: Impact{Reverts: true}, mute: true}, nil, nil, 1},
		"reconnected":     {box{impact: Impact{Reverts: true, Reconnect: &Reconnect{}}, down: time.Minute}, nil, nil, 1},
		"not verified":    {box{impact: Impact{Reverts: true}, ignore: true}, nil, ErrUnverified, 0},
		"no way back":     {box{impact: Impact{Reverts: true, Reconnect: &Reconnect{}}, down: time.Hour}, nil, ErrDisconnected, 0},
		"confirm fails":   {box{impact: Impact{Reverts: true}}, lost, lost, 1},
		"without reverts": {box{}, lost, lost, 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := &tentative{box: &tc.box, fail: tc.fail}
				b.open = true
				err := Save(t.Context(), b, Edit[entry]{After: &entry{Name: "x"}})
				if !errors.Is(err, tc.err) || errors.Is(err, ErrReverting) != (err != nil && b.impact.Reverts) {
					t.Errorf("got %v, want %v", err, tc.err)
				}
				if b.confirms != tc.confirms || b.writes != 1 {
					t.Errorf("%d confirms and %d writes", b.confirms, b.writes)
				}
			})
		})
	}
}

type orderedBox struct{ *box }

func (orderedBox) Ordered() {}

func TestExpected(t *testing.T) {
	a, b, c, x := entry{ID: "0", Name: "a"}, entry{ID: "1", Name: "b"}, entry{ID: "2", Name: "c"}, entry{Name: "x"}
	pos := func(n int) *int { return &n }
	for name, tc := range map[string]struct {
		edit Edit[entry]
		want string // names, or the error
	}{
		"add":          {Edit[entry]{After: &x}, "abcx"},
		"add first":    {Edit[entry]{After: &x, At: pos(0)}, "xabc"},
		"replace":      {Edit[entry]{Before: &b, After: &x}, "axc"},
		"remove":       {Edit[entry]{Before: &b}, "ac"},
		"move down":    {Edit[entry]{Before: &a, After: &a, At: pos(2)}, "bca"},
		"move up":      {Edit[entry]{Before: &c, After: &c, At: pos(0)}, "cab"},
		"out of range": {Edit[entry]{Before: &c, After: &c, At: pos(3)}, "no position 3"},
		"unknown":      {Edit[entry]{Before: &x}, ErrStale.Error()},
	} {
		got, err := expected([]entry{a, b, c}, tc.edit, true)
		names := ""
		for _, v := range got {
			names += v.Name
		}
		if err != nil {
			names = err.Error()
		}
		if !strings.Contains(names, tc.want) {
			t.Errorf("%s: got %s, want %s", name, names, tc.want)
		}
	}
	if _, err := expected([]entry{a}, Edit[entry]{Before: &a, After: &a, At: pos(0)}, false); err == nil {
		t.Error("moved an item of an unordered list")
	}
	if sameItems([]entry{a, b}, []entry{b, a}, true) || !sameItems([]entry{a, b}, []entry{b, a}, false) {
		t.Error("order matters only in ordered lists")
	}
}

func TestPlan(t *testing.T) {
	ctx := t.Context()
	b := &box{open: true, items: []entry{{Name: "a", Key: NewSecret("old")}}, impact: Impact{Warning: "careful"}}
	items, _ := b.List(ctx)
	after := items[0]
	c, err := Plan(ctx, b, Edit[entry]{Before: &items[0], After: &after})
	if err != nil || !c.Unchanged {
		t.Errorf("got %+v, %v, want no change", c, err)
	}
	after.Key = NewSecret("new")
	c, err = Plan(ctx, b, Edit[entry]{Before: &items[0], After: &after})
	if err != nil || c.Unchanged || !slices.Equal(c.Secrets, []string{"key"}) || c.Impact.Warning != "careful" || b.writes != 0 {
		t.Errorf("got %+v, %v after %d writes", c, err, b.writes)
	}
	// The router does not send the new key back.
	if err := c.Do(ctx); err != nil || b.items[0].Key != NewSecret("new") {
		t.Errorf("got %v, %+v", err, b.items)
	}
	if _, err := Plan(ctx, orderedBox{b}, Edit[entry]{Before: &items[0], After: &items[0], At: new(int)}); err != nil {
		t.Errorf("planning a move: %v", err)
	}
}

// wrong has an Impact with another signature, which must not be ignored.
type wrong struct{ Editor[entry] }

func (wrong) Impact(context.Context, entry) (Impact, error) { return Impact{}, nil }

func TestDriverBugsWriteNothing(t *testing.T) {
	b := &box{open: true, impact: Impact{Reconnect: &Reconnect{}}}
	add := Edit[entry]{After: &entry{Name: "x"}}
	for name, ed := range map[string]Editor[entry]{
		"wrong signature": wrong{b},
		"cannot confirm":  &box{open: true, impact: Impact{Reverts: true}},
		"cannot reopen": struct {
			Editor[entry]
			Impacter[Edit[entry]]
		}{b, b},
	} {
		if err := Save(t.Context(), ed, add); err == nil || !strings.Contains(err.Error(), "driver bug") {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if b.writes != 0 {
		t.Errorf("wrote %d times", b.writes)
	}
}
