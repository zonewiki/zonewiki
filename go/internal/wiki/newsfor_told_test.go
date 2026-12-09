package wiki

import (
	"os"
	"reflect"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/tasklogic"

	"zonewiki/internal/taskmodel"
)

// newsForToldRow: a shared task and the wiki around it, and whether its
// reader is told frank's comment on it (has it, made it, follows it or its
// list, and still writes where it is and sees it).
type newsForToldRow struct {
	name   string
	reader string
	wiki   func(t *testing.T, wk *Wiki)
	task   func(task *access.Task)
	told   bool
}

// newsForToldWiki: spacesWiki with the space x, where frank owns and
// alice, bob, carol (disabled) and vera (a viewer) write, the space y of
// frank's alone, and the main space where everyone reads and alice, bob
// and frank write.
func newsForToldWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := spacesWiki(t)
	writeSpace(t, wk, "x", "members = frank:owns, alice:writes, bob:writes, carol:writes, vera:writes\n")
	writeSpace(t, wk, "y", "members = frank:owns\n")
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:reads, alice:writes, bob:writes, frank:writes\n")
	return wk
}

// newsForToldTask: a task of x frank made, given to bob, followed by
// alice, with a comment of frank's after it was made.
func newsForToldTask() *access.Task {
	return &access.Task{ID: "t1", Title: "T", Owner: taskmodel.SpaceOwner("x"), List: "todo", CreatedBy: "frank",
		Assignee: "bob", Followers: []string{"alice"},
		History:  []content.HistoryEntry{{At: "2026-01-01T10:00:00Z", Event: "created", By: "frank"}},
		Comments: []content.Comment{{ID: "c1", At: "2026-01-02T10:00:00Z", By: "frank", Text: "hi"}}}
}

// NewsFor and NewsAll read who has a shared task and who follows it as
// TaskAsTold says, for every reader, and FollowedBy as followersTold says:
// a follower or assignee who no longer writes where the task is, or no
// longer sees it, is told nothing, one who does again is.
func TestNewsForMatchesToldOf(t *testing.T) {
	demote := func(who string) func(*testing.T, *Wiki) {
		return func(t *testing.T, wk *Wiki) {
			list := "members = frank:owns, " + who + ":reads"
			for _, w := range []string{"alice", "bob", "carol", "vera"} {
				if w != who {
					list += ", " + w + ":writes"
				}
			}
			writeSpace(t, wk, "x", list+"\n")
		}
	}
	disable := func(who string) func(*testing.T, *Wiki) {
		return func(_ *testing.T, wk *Wiki) { wk.Settings().Users[who].Disabled = true }
	}
	remove := func(who string) func(*testing.T, *Wiki) {
		return func(_ *testing.T, wk *Wiki) { delete(wk.Settings().Users, who) }
	}
	ended := func(t *testing.T, wk *Wiki) {
		writeSpace(t, wk, "x", "members = frank:owns, alice:writes, bob:writes\nended = yes\n")
	}
	gone := func(t *testing.T, wk *Wiki) {
		if err := os.Remove(wk.StatePath(people.SpaceFilesDir, "x")); err != nil {
			t.Fatal(err)
		}
		wk.TakeSpacesNow()
	}
	back := func(who string) func(*testing.T, *Wiki) {
		return func(t *testing.T, wk *Wiki) {
			demote(who)(t, wk)
			writeSpace(t, wk, "x", "members = frank:owns, alice:writes, bob:writes, carol:writes\n")
		}
	}
	toY := func(task *access.Task) { task.Owner = taskmodel.SpaceOwner("y") }
	follower := func(who ...string) func(*access.Task) {
		return func(task *access.Task) { task.Assignee, task.Followers = "", who }
	}
	toMain := func(task *access.Task) { task.Owner = taskmodel.SharedOwner }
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
		{name: "assignee's space ended", reader: "bob", wiki: ended, told: true}, // AssigneeGone asks no CanSeeTask
		{name: "assignee's space's file removed", reader: "bob", wiki: gone},
		{name: "assignee's list moved to y", reader: "bob", task: toY},
		{name: "assignee back to writer", reader: "bob", wiki: back("bob"), told: true},
		{name: "no users", reader: "alice", wiki: func(_ *testing.T, wk *Wiki) { wk.Settings().Users = nil }, told: true},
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
			wiki: func(t *testing.T, wk *Wiki) { writeSpace(t, wk, place.MainSpaceFile, "members = everyone:writes\n") },
			task: func(task *access.Task) { toMain(task); follower("dana")(task) }, told: true},
		{name: "demoted reader follows the list", reader: "alice", task: func(task *access.Task) {
			toMain(task)
			task.List = "board"
			follower()(task)
		}, wiki: func(t *testing.T, wk *Wiki) {
			clock(t, wk, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
			mustList(t, wk, "frank", "board", false)
			if _, err := wk.FollowListOp(access.AsUser("alice"), "board", true); err != nil {
				t.Fatal(err)
			}
			writeSpace(t, wk, place.MainSpaceFile, "members = everyone:reads, bob:writes, frank:writes\n")
			if wk.ListSince(&access.Task{ID: "t1", Owner: taskmodel.SharedOwner, List: "board"}, "alice") == "" {
				t.Fatal("alice doesn't follow the list board")
			}
		}, told: true},
		{name: "closed, follower writes", reader: "alice", task: func(task *access.Task) {
			task.ClosedAt = "2026-01-03T10:00:00Z"
			task.History = append(task.History, content.HistoryEntry{At: task.ClosedAt, Event: "closed", By: "frank"})
		}, told: true},
		{name: "closed, follower demoted", reader: "alice", wiki: demote("alice"), task: func(task *access.Task) {
			task.ClosedAt = "2026-01-03T10:00:00Z"
			task.History = append(task.History, content.HistoryEntry{At: task.ClosedAt, Event: "closed", By: "frank"})
		}},
		// A private space's task is nobody's news (NewsFor returns early); only
		// FollowedBy is compared here. No space file is made, so none is gone.
		{name: "private space's task (no news)", reader: "alice", task: func(task *access.Task) {
			task.Owner = taskmodel.PrivateSpaceOwner("alice", "shed")
		}},
	}
	readers := []string{"alice", "bob", "carol", "dana", "erin", "frank", "vera", "dev", "nobody"}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			wk := newsForToldWiki(t)
			if row.wiki != nil {
				row.wiki(t, wk)
			}
			task := newsForToldTask()
			if row.task != nil {
				row.task(task)
			}
			if got := wk.NewsFor(task, access.AsUser(row.reader)).Kind == tasklogic.NewsComment; got != row.told {
				t.Errorf("%s is told frank's comment: %v, want %v", row.reader, got, row.told)
			}
			told := wk.TaskAsTold(task)
			for _, name := range readers {
				user, since := access.AsUser(name), wk.ListSince(task, name)
				if task.Private() { // NewsFor's own early answer
					if wk.NewsFor(task, user) != (News{}) || wk.NewsAll(task, user) != nil {
						t.Errorf("%s has news of a private task", name)
					}
				} else {
					if got, want := wk.NewsFor(task, user), tasklogic.NewsIn(told, wk.HistoryWithSeen(task), user, since); got != want {
						t.Errorf("NewsFor %s: %+v, TaskAsTold says %+v", name, got, want)
					}
					if got, want := wk.NewsAll(task, user), tasklogic.NewsAllIn(told, wk.HistoryWithSeen(task), user, since); !reflect.DeepEqual(got, want) {
						t.Errorf("NewsAll %s: %+v, TaskAsTold says %+v", name, got, want)
					}
				}
				if got, want := wk.FollowedBy(task, name), slices.Contains(wk.FollowersTold(task), name); got != want {
					t.Errorf("FollowedBy %s: %v, followersTold says %v", name, got, want)
				}
			}
		})
	}
}
