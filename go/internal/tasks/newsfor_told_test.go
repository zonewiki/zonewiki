package tasks

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

// newsForToldRow: a shared task and the wiki around it, and whether its
// reader is told frank's comment on it (has it, made it, follows it or its
// list, and still writes where it is and sees it).
type newsForToldRow struct {
	name   string
	reader string
	wiki   func(t *testing.T, cn *Tasks)
	task   func(task *access.Task)
	told   bool
}

// newsForToldWiki: spacesWiki with the space x, where frank owns and
// alice, bob, carol (disabled) and vera (a viewer) write, the space y of
// frank's alone, and the main space where everyone reads and alice, bob
// and frank write.
func newsForToldWiki(t *testing.T) *Tasks {
	t.Helper()
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "x", "members = frank:owns, alice:writes, bob:writes, carol:writes, vera:writes\n")
	accesstest.WriteSpace(t, cn.Access, "y", "members = frank:owns\n")
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = everyone:reads, alice:writes, bob:writes, frank:writes\n")
	return cn
}

// newsForToldTask: a task of x frank made, given to bob, followed by
// alice, with a comment of frank's after it was made.
func newsForToldTask() *access.Task {
	return &access.Task{ID: "t1", Title: "T", Owner: taskmodel.SpaceOwner("x"), List: "todo", CreatedBy: "frank",
		Assignee: "bob", Followers: []string{"alice"},
		History:  []HistoryEntry{{At: "2026-01-01T10:00:00Z", Event: "created", By: "frank"}},
		Comments: []Comment{{ID: "c1", At: "2026-01-02T10:00:00Z", By: "frank", Text: "hi"}}}
}

// NewsFor and NewsAll read who has a shared task and who follows it as
// TaskAsTold says, for every reader, and FollowedBy as FollowersTold says:
// a follower or assignee who no longer writes where the task is, or no
// longer sees it, is told nothing, one who does again is.
func TestNewsForMatchesToldOf(t *testing.T) {
	demote := func(who string) func(*testing.T, *Tasks) {
		return func(t *testing.T, cn *Tasks) {
			list := "members = frank:owns, " + who + ":reads"
			for _, w := range []string{"alice", "bob", "carol", "vera"} {
				if w != who {
					list += ", " + w + ":writes"
				}
			}
			accesstest.WriteSpace(t, cn.Access, "x", list+"\n")
		}
	}
	disable := func(who string) func(*testing.T, *Tasks) {
		return func(_ *testing.T, cn *Tasks) { cn.Settings().Users[who].Disabled = true }
	}
	remove := func(who string) func(*testing.T, *Tasks) {
		return func(_ *testing.T, cn *Tasks) { delete(cn.Settings().Users, who) }
	}
	ended := func(t *testing.T, cn *Tasks) {
		accesstest.WriteSpace(t, cn.Access, "x", "members = frank:owns, alice:writes, bob:writes\nended = yes\n")
	}
	gone := func(t *testing.T, cn *Tasks) {
		if err := os.Remove(cn.StatePath(people.SpaceFilesDir, "x")); err != nil {
			t.Fatal(err)
		}
		cn.TakeSpacesNow()
	}
	back := func(who string) func(*testing.T, *Tasks) {
		return func(t *testing.T, cn *Tasks) {
			demote(who)(t, cn)
			accesstest.WriteSpace(t, cn.Access, "x", "members = frank:owns, alice:writes, bob:writes, carol:writes\n")
		}
	}
	toY := func(task *access.Task) { task.Owner = taskmodel.SpaceOwner("y") }
	follower := func(who ...string) func(*access.Task) {
		return func(task *access.Task) { task.Assignee, task.Followers = "", who }
	}
	toMain := func(task *access.Task) { task.Owner = taskmodel.SharedOwner() }
	rows := []newsForToldRow{
		{name: "follower writes", reader: "alice", told: true},
		{name: "follower demoted to reader", reader: "alice", wiki: demote("alice")},
		{name: "follower disabled", reader: "alice", wiki: disable("alice")},
		{name: "follower removed", reader: "alice", wiki: remove("alice")},
		{name: "follower's space ended", reader: "alice", wiki: ended},
		{name: "follower's space's file removed", reader: "alice", wiki: gone},
		{name: "follower's list moved to y", reader: "alice", task: toY},
		{name: "follower back to writer", reader: "alice", wiki: back("alice"), told: true},
		{name: "assignee writes", reader: "bob", told: true},
		{name: "assignee demoted to reader", reader: "bob", wiki: demote("bob")},
		{name: "assignee disabled", reader: "bob", wiki: disable("bob")},
		{name: "assignee removed", reader: "bob", wiki: remove("bob")},
		{name: "assignee's space ended", reader: "bob", wiki: ended}, // closed: nobody hears of its tasks
		{name: "assignee's space's file removed", reader: "bob", wiki: gone},
		{name: "assignee's list moved to y", reader: "bob", task: toY},
		{name: "assignee back to writer", reader: "bob", wiki: back("bob"), told: true},
		{name: "maker who is a demoted follower", reader: "alice", wiki: demote("alice"),
			task: func(task *access.Task) { task.CreatedBy = "alice" }, told: true},
		{name: "follower listed twice", reader: "alice", task: follower("alice", "bob", "alice"), told: true},
		{name: "demoted follower listed twice", reader: "alice", wiki: demote("alice"), task: follower("alice", "alice")},
		{name: "group as follower", reader: "alice", task: follower("dev", "ops")},
		{name: "reader not a follower, another told", reader: "carol", task: follower("alice", "bob")},
		{name: "viewer follows", reader: "vera", task: follower("vera"), told: true},
		{name: "viewer has it", reader: "vera", task: func(task *access.Task) { task.Assignee = "vera" }},
		{name: "main space, follower writes", reader: "alice", task: toMain, told: true},
		{name: "main space, follower reads", reader: "dana", task: func(task *access.Task) { toMain(task); follower("dana")(task) }},
		{name: "main space, everyone writes", reader: "dana",
			wiki: func(t *testing.T, cn *Tasks) {
				accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = everyone:writes\n")
			},
			task: func(task *access.Task) { toMain(task); follower("dana")(task) }, told: true},
		{name: "demoted reader follows the list", reader: "alice", task: func(task *access.Task) {
			toMain(task)
			task.List = "board"
			follower()(task)
		}, wiki: func(t *testing.T, cn *Tasks) {
			clock(t, cn, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
			ph := sharedtest.HoldPages(t, cn)
			mustList(t, ph, cn, "frank", "board", false)
			if _, err := cn.FollowListOp(access.AsUser("alice"), "board", true); err != nil {
				t.Fatal(err)
			}
			accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = everyone:reads, bob:writes, frank:writes\n")
			if cn.ListSince(&access.Task{ID: "t1", Owner: taskmodel.SharedOwner(), List: "board"}, "alice") == "" {
				t.Fatal("alice doesn't follow the list board")
			}
		}, told: true},
		{name: "closed, follower writes", reader: "alice", task: func(task *access.Task) {
			task.ClosedAt = "2026-01-03T10:00:00Z"
			task.History = append(task.History, HistoryEntry{At: task.ClosedAt, Event: "closed", By: "frank"})
		}, told: true},
		{name: "closed, follower demoted", reader: "alice", wiki: demote("alice"), task: func(task *access.Task) {
			task.ClosedAt = "2026-01-03T10:00:00Z"
			task.History = append(task.History, HistoryEntry{At: task.ClosedAt, Event: "closed", By: "frank"})
		}},
		// A private space's task is nobody's news (NewsFor returns early); only
		// FollowedBy is compared here. No space file is made, so none is gone.
		{name: "private space's task (no news)", reader: "alice", task: func(task *access.Task) {
			task.Owner, task.CreatedBy = taskmodel.PrivateSpaceOwner("alice", "shed"), "alice"
		}},
	}
	readers := []string{"alice", "bob", "carol", "dana", "erin", "frank", "vera", "dev", "nobody"}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			cn := newsForToldWiki(t)
			if row.wiki != nil {
				row.wiki(t, cn)
			}
			task := newsForToldTask()
			if row.task != nil {
				row.task(task)
			}
			if got := cn.NewsFor(task, access.AsUser(row.reader)).Kind == tasklogic.NewsComment; got != row.told {
				t.Errorf("%s is told frank's comment: %v, want %v", row.reader, got, row.told)
			}
			told := cn.TaskAsTold(task)
			for _, name := range readers {
				user, since := access.AsUser(name), cn.ListSince(task, name)
				if task.Private() { // NewsFor's own early answer
					if cn.NewsFor(task, user) != (tasklogic.News{}) || cn.NewsAll(task, user) != nil {
						t.Errorf("%s has news of a private task", name)
					}
				} else {
					if got, want := cn.NewsFor(task, user), tasklogic.NewsIn(told, cn.historyWithSeen(task), user, since); got != want {
						t.Errorf("NewsFor %s: %+v, TaskAsTold says %+v", name, got, want)
					}
					if got, want := cn.NewsAll(task, user), tasklogic.NewsAllIn(told, cn.historyWithSeen(task), user, since); !reflect.DeepEqual(got, want) {
						t.Errorf("NewsAll %s: %+v, TaskAsTold says %+v", name, got, want)
					}
				}
				if got, want := cn.FollowedBy(task, name), slices.Contains(cn.followersTold(task), name); got != want {
					t.Errorf("FollowedBy %s: %v, FollowersTold says %v", name, got, want)
				}
			}
		})
	}
}

// The API says how long ago a task's news was by the wiki's clock and
// timezone, which its minutes are in; nothing for a time that is none.
func TestNewsSaysHowLongAgoInTheWikisZone(t *testing.T) {
	kiritimati, err := time.LoadLocation("Pacific/Kiritimati") // 14 hours ahead of UTC
	if err != nil {
		t.Skip("no zone data:", err)
	}
	cn := newsForToldWiki(t)
	s := *cn.Settings() // the settings in effect are shared: never changed in place
	s.Zone = kiritimati
	cn.Current.Store(&s)
	clock(t, cn, time.Date(2026, 1, 2, 0, 0, 30, 0, time.UTC))
	for at, want := range map[string]string{
		"2026-01-02T14:00": "just now", "2026-01-02T09:00": "5 hours ago", "2026-01-02T09:00:00Z": "5 hours ago", "2026-01-xx": "",
	} {
		task := newsForToldTask()
		task.Comments[0].At = at
		b, err := json.Marshal(cn.APITaskFor(access.AsUser("alice"), task))
		var got struct{ News *tasklogic.CardNews }
		if err != nil || json.Unmarshal(b, &got) != nil || got.News == nil || got.News.Ago != want {
			t.Errorf("a comment at %s: news %+v (%v), want %q", at, got.News, err, want)
		}
	}
}
