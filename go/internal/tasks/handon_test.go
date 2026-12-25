package tasks

import (
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
)

// HandOnNote counts the open tasks of the main space alone, and says so: a
// user whose only open task is in a made space isn't said to have none, and
// a task file that can't be read is said, never read as no tasks.
func TestHandOnNoteSaysWhatItCounts(t *testing.T) {
	cn := narrowedMain(t)
	const elsewhere = "Tasks in other spaces aren't counted"
	accesstest.PutFile(t, cn.Access, "main/_tasks/tasks.json", []byte(`[{"id": "a", "title": "One", "assignee": "alice"}, {"id": "b", "title": "Two", "assignee": "alice"},
		{"id": "c", "title": "Hers", "assignee": "vera"}, {"id": "d", "title": "Done", "assignee": "bob", "closed_at": "2026-01-02T10:00:00"}]`))
	accesstest.PutFile(t, cn.Access, "dev/_tasks/tasks.json", []byte(`[{"id": "e", "title": "In dev", "assignee": "bob"}]`))
	for name, want := range map[string]string{
		"alice": "2 open tasks in the main space are assigned to alice and now count as no one's (the filter @none): hand them on at /tasks?assignee=alice. " + elsewhere,
		"vera":  "1 open task in the main space is assigned to vera and now counts as no one's (the filter @none): hand it on at /tasks?assignee=vera. " + elsewhere,
		"bob":   "No open task in the main space is assigned to bob. " + elsewhere,
	} {
		if got := cn.HandOnNote(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	accesstest.PutFile(t, cn.Access, "main/_tasks/tasks.json", []byte("{not tasks"))
	cn.TaskFiles.ForgetParsed()
	for _, name := range []string{"alice", "bob"} {
		if got := cn.HandOnNote(name); !strings.Contains(got, "couldn't be counted") || !strings.Contains(got, name) || strings.Contains(got, "No open task") {
			t.Errorf("%s, the main space's task file unreadable: %q", name, got)
		}
	}
}
