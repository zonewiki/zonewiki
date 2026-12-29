package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A task's line of facts, in its order: who it is of between what it is
// and when it is due; how it repeats, a kind of repeat Zonewiki doesn't
// know (from a file written by hand) said as none.
func TestTheFactsOfATaskForAnAssistant(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	tl := toolsFor(wk)
	for want, task := range map[string]access.Task{
		"status: open": {},
		"status: won't do 2026-10-05 · tags: #a #b · from: bob": {ClosedAt: "2026-10-05T10:00:00", WontDo: true, Tags: []string{"a", "b"}, CreatedBy: "bob"},
		"status: open · from: bob · importance: low · start: 2026-10-01 · due: 2026-10-02 · repeats weekly": {
			CreatedBy: "bob", Importance: "low", StartDate: "2026-10-01", DueDate: "2026-10-02",
			Recurrence: &taskmodel.Recurrence{Type: "weekly", Interval: 1, From: "due"}},
		"status: open · repeats monthly after completion":                             {Recurrence: &taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "completion"}},
		"status: open · from: alice (the user) · repeats every 3 days":                {CreatedBy: "alice", Recurrence: &taskmodel.Recurrence{Type: "daily", Interval: 3}},
		"status: open · due: 2026-10-02":                                              {DueDate: "2026-10-02", Recurrence: &taskmodel.Recurrence{Type: "hourly", Interval: 2}},
		"status: open · keep task (back to the list when done)":                       {Keep: true},
		"status: open · keep task (back to the list when done, last done 2026-10-03)": {Keep: true, LastDone: "2026-10-03"},
	} {
		task.ID, task.Title = "0a1b2c3d-0000-4000-8000-000000000001", "Sweep"
		got := tl.mcpTaskText(wiki.TaskNames{}, &task, "", access.AsUser("alice"), nil)
		if !strings.HasPrefix(got, "Task: Sweep\n"+want+"\nid: 0a1b2c3d\nurl: ") {
			t.Errorf("%q, want the facts %q", got, want)
		}
	}
}
