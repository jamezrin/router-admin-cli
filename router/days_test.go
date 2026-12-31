package router

import "testing"

func TestDays(t *testing.T) {
	for in, want := range map[string]string{
		"mon-fri": "mon-fri", "all": "mon-sun", "SUN, mon": "mon,sun", "sat-mon": "mon,sat,sun",
		"mon,tue,wed,sat": "mon-wed,sat", "thu": "thu",
	} {
		if d, err := ParseDays(in); err != nil || d.String() != want {
			t.Errorf("%q: got %q, %v, want %q", in, d, err, want)
		}
	}
	for _, in := range []string{"", "monday", "mon-", "mon,,tue", "1"} {
		if d, err := ParseDays(in); err == nil {
			t.Errorf("%q: got %q, want an error", in, d)
		}
	}
}

func TestTimeOfDay(t *testing.T) {
	for in, want := range map[string]string{"22:30": "22:30", "7:05": "07:05", "0:0": "00:00", "23:59": "23:59"} {
		if v, err := ParseTimeOfDay(in); err != nil || v.String() != want {
			t.Errorf("%q: got %q, %v, want %q", in, v, err, want)
		}
	}
	for _, in := range []string{"", "24:00", "12:60", "12", "-1:00", "12:00:00"} {
		if v, err := ParseTimeOfDay(in); err == nil {
			t.Errorf("%q: got %q, want an error", in, v)
		}
	}
}
