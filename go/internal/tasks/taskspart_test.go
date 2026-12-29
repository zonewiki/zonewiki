package tasks

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

// A request notes that some of its user's tasks or lists couldn't be read,
// by whichever of its reads met the file, and keeps it when the others read
// all of theirs; only for who sees the place: nothing for who isn't in the
// space, a connection not given Private or the space, a visitor, or, once
// the space is ended, its members; nothing either where a space's own file
// can't be read, as who is in it isn't known. The years closed say it alike,
// their lists unread too, and a count made of such reads isn't kept for the
// user's next request.
func TestARequestNotesTasksUnreadOnlyForWhoSeesTheirPlace(t *testing.T) {
	t.Parallel()
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	noPrivate := access.Asker{Name: "alice", NoPrivate: true}
	visitor := access.AsUser(store.Visitor)
	dev, hers := taskmodel.SpaceOwner("dev"), taskmodel.UserOwner("alice")
	reads := map[string]func(tk *Tasks, rq *shared.Req){
		"tasks.json":  func(tk *Tasks, rq *shared.Req) { tk.OpenTasksFor(rq) },
		"closed.json": func(tk *Tasks, rq *shared.Req) { tk.RecentClosedFor(rq) },
		"lists.json":  func(tk *Tasks, rq *shared.Req) { tk.TaskListsFor(rq) },
	}
	for file := range reads {
		for name, c := range map[string]struct {
			owner  access.Owner // whose file is broken
			ended  bool         // dev is ended
			broken bool         // dev's own file can't be read
			told   []access.Asker
			not    []access.Asker
		}{
			"a space's":           {owner: dev, told: []access.Asker{alice, noPrivate}, not: []access.Asker{bob, visitor, {}}},
			"a user's own":        {owner: hers, told: []access.Asker{alice}, not: []access.Asker{noPrivate, bob, visitor, {}}},
			"an ended space's":    {owner: dev, ended: true, not: []access.Asker{alice, bob}},
			"of a space not read": {owner: dev, broken: true, not: []access.Asker{alice, bob}},
		} {
			t.Run(file+" "+name, func(t *testing.T) {
				cn := membersWiki(t)
				path := filepath.Join(cn.TaskFiles.Dir(c.owner), file)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("{nonsense"), 0o600); err != nil {
					t.Fatal(err)
				}
				if c.ended {
					accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns\nended = yes\n")
				}
				if c.broken {
					accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns\nnokey = 1\n")
					if _, untold := cn.TaskFiles.Places(alice); !untold {
						t.Fatal("dev's own file is read")
					}
				}
				part := func(who access.Asker, want bool) {
					t.Helper()
					rq := &shared.Req{User: who}
					if reads[file](cn, rq); rq.TasksPart != want {
						t.Errorf("%+v: noted %v, want %v", who, rq.TasksPart, want)
					}
					for other, read := range reads {
						if read(cn, rq); rq.TasksPart != want {
							t.Errorf("%+v, after the read of %s too: noted %v, want %v", who, other, rq.TasksPart, want)
						}
					}
					if _, whole := cn.ClosedYearsIn(who, ""); file != "tasks.json" && whole == want {
						t.Errorf("%+v: the years closed are whole %v, want %v", who, whole, !want)
					}
					counted := 0
					for range 2 {
						rq := &shared.Req{User: who}
						cn.KeptCountsFor(rq, "mine", func() tasklogic.TaskCounts {
							counted++
							reads[file](cn, rq)
							return tasklogic.TaskCounts{}
						})
					}
					if (counted == 2) != want {
						t.Errorf("%+v: counted %d times for two requests, tasks unread %v", who, counted, want)
					}
				}
				for _, who := range c.told {
					part(who, true)
				}
				for _, who := range c.not {
					part(who, false)
				}
			})
		}
	}
}
