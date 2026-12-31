package router

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Days is a set of days of the week, written as "mon,wed" or "mon-fri".
type Days uint8

const (
	Monday Days = 1 << iota
	Tuesday
	Wednesday
	Thursday
	Friday
	Saturday
	Sunday

	EveryDay = 1<<7 - 1
)

var dayNames = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

// Has reports whether all days of x are in d.
func (d Days) Has(x Days) bool { return d&x == x }

// String joins three or more consecutive days as a range.
func (d Days) String() string {
	var parts []string
	for i := 0; i < len(dayNames); i++ {
		if !d.Has(1 << i) {
			continue
		}
		first := i
		for i+1 < len(dayNames) && d.Has(1<<(i+1)) {
			i++
		}
		if i-first < 2 {
			parts = append(parts, dayNames[first:i+1]...)
		} else {
			parts = append(parts, dayNames[first]+"-"+dayNames[i])
		}
	}
	return strings.Join(parts, ",")
}

// ParseDays reads "mon,wed", "mon-fri", "sat-mon" or "all".
func ParseDays(s string) (Days, error) {
	s = strings.ToLower(s)
	if s == "all" {
		return EveryDay, nil
	}
	var d Days
	for part := range strings.SplitSeq(s, ",") {
		from, to, ranged := strings.Cut(strings.TrimSpace(part), "-")
		if !ranged {
			to = from
		}
		i, last := slices.Index(dayNames, from), slices.Index(dayNames, to)
		if i < 0 || last < 0 {
			return 0, fmt.Errorf("%q is not a list of days, such as mon-fri,sun", s)
		}
		for ; i != last; i = (i + 1) % len(dayNames) {
			d |= 1 << i
		}
		d |= 1 << last
	}
	return d, nil
}

func (d Days) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *Days) UnmarshalText(b []byte) (err error) {
	*d, err = ParseDays(string(b))
	return err
}

// TimeOfDay is a number of minutes since midnight, written as "22:30".
type TimeOfDay uint16

func (t TimeOfDay) Hour() int { return int(t) / 60 }

func (t TimeOfDay) Minute() int { return int(t) % 60 }

func (t TimeOfDay) String() string { return fmt.Sprintf("%02d:%02d", t.Hour(), t.Minute()) }

// ParseTimeOfDay reads a time from 0:00 to 23:59.
func ParseTimeOfDay(s string) (TimeOfDay, error) {
	t, err := time.Parse("15:4", s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a time between 00:00 and 23:59", s)
	}
	return TimeOfDay(t.Hour()*60 + t.Minute()), nil
}

func (t TimeOfDay) MarshalText() ([]byte, error) { return []byte(t.String()), nil }

func (t *TimeOfDay) UnmarshalText(b []byte) (err error) {
	*t, err = ParseTimeOfDay(string(b))
	return err
}
