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
		{"id": "c", "title": "Hers", "assignee": "vera"}, {"id": "d", "title": "Done", "assignee": "bob", "closed_at": "2026-01-02T10:00:00"},
		{"id": "f", "title": "Closed since", "assignee": "bob"}, {"id": "g", "title": "Reopened", "assignee": "vera", "history": [{"at": "2026-01-03T10:00", "event": "reopened"}]}]`))
	accesstest.PutFile(t, cn.Access, "main/_tasks/closed.json", []byte(`[{"id": "f", "title": "Closed since", "assignee": "bob", "closed_at": "2026-01-03T10:00:00"},
		{"id": "g", "title": "Reopened", "assignee": "vera", "closed_at": "2026-01-02T10:00:00"}]`))
	accesstest.PutFile(t, cn.Access, "dev/_tasks/tasks.json", []byte(`[{"id": "e", "title": "In dev", "assignee": "bob"}]`))
	for name, want := range map[string]string{
		"alice": "2 open tasks in the main space are assigned to alice and now count as no one's (the filter @none): hand them on at /tasks?assignee=alice. " + elsewhere,
		"vera":  "2 open tasks in the main space are assigned to vera and now count as no one's (the filter @none): hand them on at /tasks?assignee=vera. " + elsewhere,
		"bob":   "No open task in the main space is assigned to bob. " + elsewhere,
	} {
		if got, err := cn.HandOnNote(name); err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, want)
		}
	}
	// The closed ones first, which say that bob's f is closed since.
	for _, file := range []string{"closed.json", "tasks.json"} {
		accesstest.PutFile(t, cn.Access, "main/_tasks/"+file, []byte("{not tasks"))
		cn.TaskFiles.ForgetParsed()
		for _, name := range []string{"alice", "bob"} {
			if got, err := cn.HandOnNote(name); got != "" || err == nil || !strings.Contains(err.Error(), "couldn't be counted") || !strings.Contains(err.Error(), name) {
				t.Errorf("%s, the main space's %s unreadable: %q, %v", name, file, got, err)
			}
		}
	}
}
