// Package calls holds the guardians' decisions about calls between children:
// whether a child may be called by other children at all, and the daily
// quiet time in which it may not. It decides nothing about who may talk to
// whom; that is the relationship's predicate in package authz.
package calls

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const day = 24 * 60

// QuietTime is one daily window, in minutes after local midnight, without
// calls from other children. Start == End is not a window. A window may
// cross midnight (Start > End). Off means no quiet time at all.
type QuietTime struct {
	Start, End int
	Off        bool
}

// DefaultQuiet applies to every child until a guardian changes it.
var DefaultQuiet = QuietTime{Start: 20 * 60, End: 7 * 60}

// Valid reports whether the window can be stored: quarter hours within one
// day and not empty.
func (q QuietTime) Valid() bool {
	if q.Off {
		return q.Start == 0 && q.End == 0
	}
	ok := func(m int) bool { return m >= 0 && m < day && m%15 == 0 }
	return ok(q.Start) && ok(q.End) && q.Start != q.End
}

// minuteOfDay is the wall-clock minute of t in loc. Quiet times follow the
// wall clock: in a skipped hour a boundary takes effect at the first minute
// after it, and in a repeated hour the clock crosses a boundary twice.
func minuteOfDay(t time.Time, loc *time.Location) int {
	local := t.In(loc)
	return local.Hour()*60 + local.Minute()
}

// Active reports whether t lies in the quiet time, read in loc.
func (q QuietTime) Active(t time.Time, loc *time.Location) bool {
	if q.Off || !q.Valid() || loc == nil {
		return false
	}
	m := minuteOfDay(t, loc)
	if q.Start < q.End {
		return m >= q.Start && m < q.End
	}
	return m >= q.Start || m < q.End
}

// Until returns how long it is from t to the next start of the quiet time;
// ok is false when the quiet time is off or already running.
func (q QuietTime) Until(t time.Time, loc *time.Location) (time.Duration, bool) {
	if q.Off || !q.Valid() || loc == nil || q.Active(t, loc) {
		return 0, false
	}
	local := t.In(loc)
	now := time.Duration(local.Hour())*time.Hour + time.Duration(local.Minute())*time.Minute +
		time.Duration(local.Second())*time.Second + time.Duration(local.Nanosecond())
	start := time.Duration(q.Start) * time.Minute
	d := start - now
	if d <= 0 {
		d += 24 * time.Hour
	}
	return d, true
}

// ParseClock reads "HH:MM" (or "H:MM") in quarter hours.
func ParseClock(s string) (int, bool) {
	h, m, found := strings.Cut(s, ":")
	if !found || len(h) < 1 || len(h) > 2 || len(m) != 2 {
		return 0, false
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || h[0] == '-' || h[0] == '+' || m[0] == '-' || m[0] == '+' ||
		hh < 0 || hh > 23 || mm < 0 || mm > 59 || mm%15 != 0 {
		return 0, false
	}
	return hh*60 + mm, true
}

// FormatClock writes minutes after midnight as "HH:MM".
func FormatClock(m int) string {
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}
