package calls

import (
	"testing"
	"time"
	_ "time/tzdata"
)

func zurich(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func at(loc *time.Location, day, hh, mm int) time.Time {
	return time.Date(2026, time.December, day, hh, mm, 0, 0, loc)
}

func TestDefaultQuietTimeIsTwentyToSeven(t *testing.T) {
	loc := zurich(t)
	q := DefaultQuiet
	for _, c := range []struct {
		hh, mm int
		quiet  bool
	}{{19, 59, false}, {20, 0, true}, {23, 30, true}, {0, 0, true}, {6, 59, true}, {7, 0, false}, {12, 0, false}} {
		if got := q.Active(at(loc, 1, c.hh, c.mm), loc); got != c.quiet {
			t.Errorf("%02d:%02d quiet=%v, want %v", c.hh, c.mm, got, c.quiet)
		}
	}
}

func TestQuietTimeWithinOneDayAndSwitchedOff(t *testing.T) {
	loc := zurich(t)
	school := QuietTime{Start: 8 * 60, End: 12 * 60}
	if school.Active(at(loc, 1, 7, 59), loc) || !school.Active(at(loc, 1, 8, 0), loc) || school.Active(at(loc, 1, 12, 0), loc) {
		t.Error("window inside one day")
	}
	off := QuietTime{Off: true}
	for h := 0; h < 24; h++ {
		if off.Active(at(loc, 1, h, 0), loc) {
			t.Fatalf("switched-off quiet time active at %d", h)
		}
	}
}

func TestQuietTimeUsesTheConfiguredZoneNotTheInstant(t *testing.T) {
	loc := zurich(t)
	// 19:30 UTC is 20:30 in Zurich in winter: quiet.
	if !DefaultQuiet.Active(time.Date(2026, time.December, 1, 19, 30, 0, 0, time.UTC), loc) {
		t.Fatal("zone not applied")
	}
	// Summer time: 18:30 UTC is 20:30 in Zurich.
	if !DefaultQuiet.Active(time.Date(2026, time.July, 1, 18, 30, 0, 0, time.UTC), loc) {
		t.Fatal("summer time not applied")
	}
}

// On 29 March 2026 Zurich skips 02:00 to 03:00; on 25 October 2026 it
// repeats 02:00 to 03:00. Quiet times follow the wall clock.
func TestQuietTimeOnDaylightSavingDays(t *testing.T) {
	loc := zurich(t)
	q := QuietTime{Start: 2*60 + 30, End: 6 * 60}
	// Spring: 02:30 does not exist; the window is on from 03:00.
	before := time.Date(2026, time.March, 29, 0, 59, 0, 0, time.UTC) // 01:59 CET
	after := time.Date(2026, time.March, 29, 1, 0, 0, 0, time.UTC)   // 03:00 CEST
	if q.Active(before, loc) || !q.Active(after, loc) {
		t.Error("spring forward")
	}
	// Autumn: the repeated hour is crossed twice by the clock.
	first := time.Date(2026, time.October, 25, 0, 30, 0, 0, time.UTC)  // 02:30 CEST
	gap := time.Date(2026, time.October, 25, 1, 15, 0, 0, time.UTC)    // 02:15 CET
	second := time.Date(2026, time.October, 25, 1, 30, 0, 0, time.UTC) // 02:30 CET
	if !q.Active(first, loc) || q.Active(gap, loc) || !q.Active(second, loc) {
		t.Error("fall back follows the wall clock")
	}
}

func TestUntilQuietWarnsBeforeTheStart(t *testing.T) {
	loc := zurich(t)
	if d, ok := DefaultQuiet.Until(at(loc, 1, 19, 55), loc); !ok || d != 5*time.Minute {
		t.Fatalf("until: %v %v", d, ok)
	}
	if _, ok := DefaultQuiet.Until(at(loc, 1, 21, 0), loc); ok {
		t.Fatal("already quiet")
	}
	if _, ok := (QuietTime{Off: true}).Until(at(loc, 1, 19, 55), loc); ok {
		t.Fatal("no quiet time")
	}
}

func TestQuietTimeValidation(t *testing.T) {
	for _, q := range []QuietTime{{Start: -15, End: 60}, {Start: 0, End: 24 * 60}, {Start: 10, End: 60}, {Start: 60, End: 60}} {
		if q.Valid() {
			t.Errorf("accepted %+v", q)
		}
	}
	for _, q := range []QuietTime{DefaultQuiet, {Start: 0, End: 15}, {Start: 23*60 + 45, End: 0}, {Off: true}} {
		if !q.Valid() {
			t.Errorf("refused %+v", q)
		}
	}
}

func TestParseClockAcceptsQuarterHours(t *testing.T) {
	for in, want := range map[string]int{"20:00": 1200, "07:00": 420, "7:15": 435, "00:00": 0, "23:45": 1425} {
		if got, ok := ParseClock(in); !ok || got != want {
			t.Errorf("%q -> %d %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "24:00", "20:10", "20", "-1:00", "20:00:00", "ab:cd", " 20:00"} {
		if _, ok := ParseClock(in); ok {
			t.Errorf("accepted %q", in)
		}
	}
	if FormatClock(435) != "07:15" {
		t.Error("format")
	}
}
