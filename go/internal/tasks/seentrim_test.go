package tasks

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/taskmodel"
)

// A file of over 300 looks loses, at the next look, those at tasks closed
// for two months and at tasks that are gone. One at a task that can't be
// read now (its file unreadable) or seen (its space closed, or another's
// private task) stays, and while any task can't be read no look counts as
// one at a task that is gone, though the file stays over 300 for it.
func TestAFullFileOfLooksKeepsThoseOfTasksNotReadOrSeen(t *testing.T) {
	const journal, open = "~alice/journal", "title = Journal\n"
	const long, kept = "closedlong", "opened closednow ops unseen journal"
	for name, c := range map[string]struct {
		broken string // the task file no one can read
		closed string // the space that is closed
		gone   bool   // every task could be read: a task found nowhere is gone
	}{
		"all read":                           {gone: true},
		"a file unread":                      {broken: "ops"},
		"a private space closed":             {closed: journal, gone: true},
		"a made space closed":                {closed: "ops", gone: true},
		"a closed private space's file":      {broken: "journal", closed: journal},
		"a file of a space she doesn't see":  {broken: "unseen"},
		"the file of tasks closed for years": {broken: "archive"},
	} {
		t.Run(name, func(t *testing.T) {
			tk := membersWiki(t)
			accesstest.WriteSpace(t, tk.Access, journal, open)
			accesstest.WriteSpace(t, tk.Access, "ops", "members = alice:owns\n")
			now, alices := tk.Now(), taskmodel.UserOwner("alice")
			put := func(path, id string, months int) string {
				task := &access.Task{ID: id, Title: id, CreatedAt: "2020-01-01T10:00:00"}
				if months > 0 {
					task.ClosedAt = now.AddDate(0, 0, -30*months).Format("2006-01-02T15:04:05")
				}
				storeTasksByHand(t, tk, path, task)
				return path
			}
			files := map[string]string{
				"opened":    put(tk.TaskFiles.OpenPath(alices), "opened", 0),
				"closednow": put(tk.TaskFiles.PathIn(alices, "", "closed.json"), "closednow", 1),
				"archive":   put(tk.TaskFiles.PathIn(alices, "", "closed-2020-02.json"), long, 4),
				"ops":       put(tk.TaskFiles.OpenPath(taskmodel.SpaceOwner("ops")), "ops", 0),
				"unseen":    put(tk.TaskFiles.OpenPath(taskmodel.UserOwner("bob")), "unseen", 0),
				"journal":   put(tk.TaskFiles.OpenPath(taskmodel.PrivateSpaceOwner("alice", "journal")), "journal", 0),
			}
			if c.closed != "" {
				accesstest.WriteSpace(t, tk.Access, c.closed, open+"members = alice:owns\nended = yes\n")
			}
			if c.broken != "" {
				accesstest.ByHandAt(t, tk.Access, files[c.broken], "[{")
			}
			tk.TaskFiles.ForgetParsed()

			looks := map[string]Look{}
			for _, id := range strings.Fields(kept + " " + long) {
				looks[id] = Look{At: "2026-01-01T10:00"}
			}
			for i := len(looks); i <= seenKept; i++ {
				looks[fmt.Sprintf("gone%d", i)] = Look{At: "2026-01-01T10:00"}
			}
			text, _ := json.Marshal(looks)
			if err := atomicfile.WriteOwnerOnly(tk.SeenPath("alice"), string(text)); err != nil {
				t.Fatal(err)
			}
			tk.TaskFiles.Lock() // as a task's write, which every look is part of
			tk.MarkSeen("alice", &access.Task{ID: "opened"})
			tk.TaskFiles.Unlock()

			tk.seenStore.by = nil // what the file says
			has := func(id string) bool { _, ok := tk.seenOf(id)["alice"]; return ok }
			for _, id := range strings.Fields(kept) {
				if !has(id) {
					t.Errorf("her look at %s is lost", id)
				}
			}
			if has(long) != (c.broken == "archive") {
				t.Errorf("her look at a task closed for months kept: %v", has(long))
			}
			if has("gone300") == c.gone {
				t.Errorf("her look at a task found nowhere kept: %v", has("gone300"))
			}
		})
	}
}
