package taskmodel

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// recurrenceDay: the day "2006-01-02" as the series' dates are made.
func recurrenceDay(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.ParseInLocation("2006-01-02", s, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// The next occurrence of a series: one step from its date, in its unit
// and interval; a month's day clamped to the month's last and the day of
// month remembered (rec.Day), so a series on the 31st or on Feb 29
// returns to it; caught up to today (after today, skip); stepped from
// today when it runs from the completion (not anchored: no day kept).
func TestNextOccurrence(t *testing.T) {
	t.Parallel()
	const today = "2026-12-11"
	for _, c := range []struct {
		name, rtype     string
		interval, day   int
		base            string
		anchored, after bool
		want            string
		wantDay         int
	}{
		{"daily", "daily", 1, 0, "2099-01-10", true, false, "2099-01-11", 0},
		{"every 3 days", "daily", 3, 0, "2099-01-10", true, false, "2099-01-13", 0},
		{"weekly", "weekly", 1, 0, "2099-01-03", true, false, "2099-01-10", 0},
		{"every 2 weeks", "weekly", 2, 0, "2099-01-03", true, false, "2099-01-17", 0},
		{"monthly", "monthly", 1, 0, "2099-01-15", true, false, "2099-02-15", 15},
		{"Jan 31 clamps to Feb 28", "monthly", 1, 0, "2099-01-31", true, false, "2099-02-28", 31},
		{"Jan 31 to Feb 29 in a leap year", "monthly", 1, 0, "2096-01-31", true, false, "2096-02-29", 31},
		{"Mar 31 to Apr 30", "monthly", 1, 0, "2099-03-31", true, false, "2099-04-30", 31},
		{"from Feb 28 back to the 31st", "monthly", 1, 31, "2099-02-28", true, false, "2099-03-31", 31},
		{"and on to Apr 30", "monthly", 1, 31, "2099-03-31", true, false, "2099-04-30", 31},
		{"yearly", "yearly", 1, 0, "2026-07-01", true, false, "2027-07-01", 1},
		{"Feb 29 clamps to Feb 28", "yearly", 1, 0, "2028-02-29", true, false, "2029-02-28", 29},
		{"Feb 29 kept through 2093", "yearly", 1, 0, "2092-02-29", true, false, "2093-02-28", 29},
		{"Feb 28 in 2094", "yearly", 1, 29, "2093-02-28", true, false, "2094-02-28", 29},
		{"Feb 28 in 2095", "yearly", 1, 29, "2094-02-28", true, false, "2095-02-28", 29},
		{"Feb 29 in the leap year 2096", "yearly", 1, 29, "2095-02-28", true, false, "2096-02-29", 29},
		{"the largest interval stays in the calendar", "daily", RecIntervalMax, 0, "2099-01-01", true, false, "2101-09-27", 0},
		{"an overdue daily catches up to today", "daily", 1, 0, "2026-11-11", true, false, today, 0},
		{"an overdue weekly keeps its weekday", "weekly", 1, 0, "2026-11-11", true, false, "2026-12-16", 0},
		{"completing an overdue daily lands today", "daily", 1, 0, "2026-12-08", true, false, today, 0},
		{"from the completion: today and 3 days", "daily", 3, 0, today, false, false, "2026-12-14", 0},
		{"from the completion keeps no day of month", "monthly", 1, 0, today, false, false, "2027-01-11", 0},
		{"skipping an overdue daily: tomorrow", "daily", 1, 0, "2026-12-08", true, true, "2026-12-12", 0},
		{"skipping a daily due today: tomorrow", "daily", 1, 0, today, true, true, "2026-12-12", 0},
		{"skipping an overdue weekly: the first after today", "weekly", 1, 0, "2026-12-01", true, true, "2026-12-15", 0},
	} {
		rec := &Recurrence{Type: c.rtype, Interval: c.interval, From: "due", Day: c.day}
		got, next := NextOccurrence(rec, recurrenceDay(t, c.base), c.anchored, recurrenceDay(t, today), c.after)
		if got.Format("2006-01-02") != c.want || next.Day != c.wantDay {
			t.Errorf("%s: next %s day %d, want %s day %d", c.name, got.Format("2006-01-02"), next.Day, c.want, c.wantDay)
		}
		if next.Type != c.rtype || next.Interval != c.interval || next == rec {
			t.Errorf("%s: the next occurrence's series is %+v, a copy of %+v wanted", c.name, next, rec)
		}
	}
}

// A recurrence as a request or a snapshot gives it: a type Zonewiki
// knows, else none; an interval out of 1..RecIntervalMax or no number is
// 1; from is "due" unless "completion"; a day of month 1..31 and a lead
// of 0 or more are kept.
func TestCleanRecurrence(t *testing.T) {
	t.Parallel()
	lead := 2
	for _, c := range []struct {
		raw  string
		want *Recurrence
	}{
		{`{"type": "hourly"}`, nil},
		{`{"interval": 2}`, nil},
		{`"daily"`, nil},
		{`{"type": "daily", "interval": "x"}`, &Recurrence{Type: "daily", Interval: 1, From: "due"}},
		{`{"type": "yearly", "interval": 100000}`, &Recurrence{Type: "yearly", Interval: 1, From: "due"}},
		{`{"type": "weekly", "interval": 999, "from": "completion"}`, &Recurrence{Type: "weekly", Interval: 999, From: "completion"}},
		{`{"type": "monthly", "day": 31, "lead": 2}`, &Recurrence{Type: "monthly", Interval: 1, From: "due", Day: 31, Lead: &lead}},
		{`{"type": "monthly", "day": 32, "lead": -1, "from": "plan"}`, &Recurrence{Type: "monthly", Interval: 1, From: "due"}},
	} {
		if got := CleanRecurrence(json.RawMessage(c.raw)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("CleanRecurrence(%s) = %+v, want %+v", c.raw, got, c.want)
		}
	}
}
