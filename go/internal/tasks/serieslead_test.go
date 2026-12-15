package tasks

import (
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared/sharedtest"
)

// A series whose start and due date span the night the clocks go forward
// (Vienna, 29 to 30 March 2026, a 23-hour day) keeps its one-day lead in
// the next occurrence, not a start on the due date.
func TestSeriesLeadOverTheSpringClockChange(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	vienna, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Skip("no zone data:", err)
	}
	s := *cn.Settings() // the settings in effect are shared: never changed in place
	s.Zone = vienna
	cn.Current.Store(&s)
	clock(t, cn, time.Date(2026, 3, 20, 9, 0, 0, 0, time.UTC))
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "alice", "Bins out", false, "start_date", "2026-03-29", "due_date", "2026-03-30", "rec_type", "weekly")
	done := jsonobj.Obj{}
	done.Set("completed", true)
	if _, err := cn.UpdateTask(access.AsUser("alice"), task.ID, done, ""); err != nil {
		t.Fatal(err)
	}
	for _, o := range cn.TaskFiles.Open(access.AsUser("alice")) {
		if o.SpawnedFrom == task.ID {
			if o.StartDate != "2026-04-05" || o.DueDate != "2026-04-06" {
				t.Errorf("next occurrence starts %s, due %s; want 2026-04-05, 2026-04-06", o.StartDate, o.DueDate)
			}
			return
		}
	}
	t.Fatal("no next occurrence")
}
