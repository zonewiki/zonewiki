package wiki

import (
	"os"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/people"
	"zonewiki/internal/place"

	"zonewiki/internal/taskmodel"
)

// heldWiki: alice owns the space recipes and bob writes there, dana is an
// admin; the settings file's path, to change it.
func heldWiki(t *testing.T) (*Wiki, string) {
	t.Helper()
	wk, path := configWiki(t, userSection("alice", "")+userSection("bob", "")+userSection("dana", "role = admin\n"))
	writeSpace(t, wk, "recipes", "members = alice:owns, bob:writes\n")
	return wk, path
}

// userSection: the settings file's section of the user name, with more.
func userSection(name, more string) string {
	return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
}

// whileHeld: change is made while a request is held open (BeginRequest),
// so it waits for that request; check is asked then, before it ends.
func whileHeld(t *testing.T, wk *Wiki, change, check func()) {
	t.Helper()
	before := wk.Settings()
	wk.BeginRequest()
	defer wk.EndRequest()
	change()
	if wk.Settings() != before || wk.LatestSettings() == before {
		t.Fatal("the change isn't waiting for the request held open")
	}
	check()
}

// writeSettings: the settings file is text, read as a running Zonewiki
// reads it.
func writeSettings(t *testing.T, wk *Wiki, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := wk.reloadSettings(); err != nil {
		t.Fatal(err)
	}
}

// A change that takes a write from someone holds for their writes at once,
// while a request running holds the settings in effect back: lowered to
// read in a space, removed from it, the space ended or its file broken,
// their role lowered to viewer, their account removed or disabled (then
// nowhere, their own place neither), users given up for a password. A page, a task, a task's files, an upload and the guide are
// each refused; what they read follows at the swap, as before.
func TestAWriteIsRefusedAtOnceByAChangeWaiting(t *testing.T) {
	t.Parallel()
	bob := access.AsUser("bob")
	page := place.SpaceFolder("recipes") + "/soup"
	recipes := access.SpacePlace("recipes")
	for name, change := range map[string]func(*testing.T, *Wiki, string){
		"lowered to read": func(t *testing.T, wk *Wiki, _ string) {
			writeSpace(t, wk, "recipes", "members = alice:owns, bob:reads\n")
		},
		"removed": func(t *testing.T, wk *Wiki, _ string) { writeSpace(t, wk, "recipes", "members = alice:owns\n") },
		"ended": func(t *testing.T, wk *Wiki, _ string) {
			writeSpace(t, wk, "recipes", "members = alice:owns, bob:writes\nended = yes\n")
		},
		"broken": func(t *testing.T, wk *Wiki, _ string) {
			writeSpace(t, wk, "recipes", "members = alice:owns, bob:writes\n[x\n")
		},
		"a viewer": func(t *testing.T, wk *Wiki, path string) {
			writeSettings(t, wk, path, userSection("alice", "")+userSection("bob", "role = viewer\n"))
		},
		"deleted": func(t *testing.T, wk *Wiki, path string) { writeSettings(t, wk, path, userSection("alice", "")) },
		"disabled": func(t *testing.T, wk *Wiki, path string) {
			writeSettings(t, wk, path, userSection("alice", "")+userSection("bob", "disabled = yes\n"))
		},
		"a password": func(t *testing.T, wk *Wiki, path string) {
			writeSettings(t, wk, path, "password = "+people.HashPassword("pw")+"\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, path := heldWiki(t)
			if !wk.CanWrite(bob, page) || wk.MayWriteTasksAt(bob, recipes) != nil {
				t.Fatal("bob doesn't write in recipes before the change")
			}
			whileHeld(t, wk, func() { change(t, wk, path) }, func() {
				if wk.CanWrite(bob, page) {
					t.Error("bob writes a page of recipes")
				}
				if wk.MayWriteTasksAt(bob, recipes) == nil || wk.MayWriteTaskFiles(bob, taskmodel.SpaceOwner("recipes")) == nil {
					t.Error("bob writes the tasks of recipes")
				}
				if wk.MayUpload(bob, recipes) == nil {
					t.Error("bob uploads to recipes")
				}
				if gone := name == "deleted" || name == "disabled" || name == "a password"; gone && (wk.CanWrite(bob, "soup") || wk.CanWrite(bob, place.UserFolder("bob")+"/notes")) {
					t.Error("bob, whose account went, writes in the main space or his own")
				}
				if name != "a password" && !wk.CanSee(bob, page) {
					t.Error("what bob reads changed before the swap")
				}
			})
		})
	}
}

// Who was a viewer and is raised writes from the swap on, not in the
// request running before it; an admin demoted writes the wiki's guide and
// passes the admin's gates no more at once, and a viewer or a read-only
// connection is capped at once too (CapRefused).
func TestARaiseWaitsAndADemotionHoldsAtOnce(t *testing.T) {
	t.Parallel()
	wk, path := configWiki(t, userSection("alice", "")+userSection("bob", "role = viewer\n")+userSection("dana", "role = admin\n"))
	bob, dana := access.AsUser("bob"), access.AsUser("dana")
	if wk.CanWrite(bob, "soup") || !wk.CanWrite(dana, access.GuideSlug) || !wk.AdminWrites(dana) {
		t.Fatal("before the change: bob writes, or dana doesn't")
	}
	whileHeld(t, wk, func() {
		writeSettings(t, wk, path, userSection("alice", "role = viewer\n")+userSection("bob", "")+userSection("dana", ""))
	}, func() {
		if wk.CanWrite(bob, "soup") {
			t.Error("bob writes before the swap")
		}
		if wk.CanWrite(dana, access.GuideSlug) || wk.AdminWrites(dana) {
			t.Error("dana writes the guide or passes the admin's gates")
		}
		if wk.MayWriteTasks(access.AsUser("alice")) == nil {
			t.Error("alice, a viewer now, writes tasks")
		}
	})
	if !wk.CanWrite(bob, "soup") {
		t.Error("bob doesn't write after the swap")
	}
}

// A write is asked once where no change waits, twice while one does.
func TestAWriteIsAskedOnceWhereNoChangeWaits(t *testing.T) {
	t.Parallel()
	wk, path := heldWiki(t)
	asks := 0
	count := func(access.Asker) bool { asks++; return true }
	wk.UnderBoth(access.AsUser("bob"), count)
	if asks != 1 {
		t.Errorf("asked %d times with no change waiting", asks)
	}
	whileHeld(t, wk, func() { writeSettings(t, wk, path, userSection("bob", "")) }, func() {
		asks = 0
		wk.UnderBoth(access.AsUser("bob"), count)
		if asks != 2 {
			t.Errorf("asked %d times with a change waiting", asks)
		}
	})
}

// An owner lowered to writes while a request holds the change back owns
// nothing from then on: no list of the space to manage, no task to delete
// for good, no comment of another's to remove (OwnsTasksAt), and the space
// not to manage either.
func TestAnOwnerLoweredOwnsNothingAtOnce(t *testing.T) {
	t.Parallel()
	wk, _ := heldWiki(t)
	alice, recipes := access.AsUser("alice"), access.SpacePlace("recipes")
	if !wk.OwnsTasksAt(alice, recipes) {
		t.Fatal("alice doesn't own recipes' tasks before the change")
	}
	whileHeld(t, wk, func() { writeSpace(t, wk, "recipes", "members = alice:writes, bob:owns\n") }, func() {
		if wk.OwnsTasksAt(alice, recipes) {
			t.Error("alice, lowered to writes, still owns the tasks and lists of recipes")
		}
		if wk.ManagesSpace(alice, "recipes") {
			t.Error("alice, lowered to writes, still manages recipes")
		}
		if err := wk.SpaceListedOp(alice, "recipes", true); err == nil || wk.OwnsSpace(alice, "recipes") {
			t.Errorf("alice, lowered to writes, still lists recipes: %v", err)
		}
	})
}

// Listing turned off while a request holds the change back holds at once:
// no space is listed, and its owner marks it listed no more.
func TestListingTurnedOffHoldsAtOnce(t *testing.T) {
	t.Parallel()
	wk, path := heldWiki(t)
	alice := access.AsUser("alice")
	writeSpace(t, wk, "recipes", "members = alice:owns, bob:writes\nlisted = yes\n")
	if !wk.ListingOn() || !wk.OwnsSpace(alice, "recipes") {
		t.Fatal("listing is off, or alice doesn't own recipes, before the change")
	}
	whileHeld(t, wk, func() {
		writeSettings(t, wk, path, "listed-spaces = no\n"+userSection("alice", "")+userSection("bob", "")+userSection("dana", "role = admin\n"))
	}, func() {
		if wk.ListingOn() {
			t.Error("listing is on under the change waiting")
		}
		if err := wk.SpaceListedOp(alice, "recipes", false); err == nil {
			t.Error("alice unlisted recipes with listing off under the change waiting")
		}
	})
}

// A wiki given users while a request holds the change back: what anyone
// deleted without users (another's task for good, another's comment) is
// asked under the users from then on, where alice owns nothing.
func TestADeletionIsAskedUnderTheUsersGivenAtOnce(t *testing.T) {
	t.Parallel()
	wk, path := configWiki(t, "")
	alice := access.AsUser("alice")
	task := &access.Task{Owner: taskmodel.SharedOwner, CreatedBy: "bob"}
	comment := content.Comment{By: "bob"}
	if !wk.MayDeleteTask(alice, task) || !wk.MayChangeComment(alice, task, comment, true) {
		t.Fatal("without users alice doesn't delete bob's task and comment")
	}
	whileHeld(t, wk, func() { writeSettings(t, wk, path, userSection("alice", "")+userSection("bob", "")) }, func() {
		if wk.MayDeleteTask(alice, task) {
			t.Error("alice deletes bob's task for good under the users given")
		}
		if wk.MayChangeComment(alice, task, comment, true) {
			t.Error("alice deletes bob's comment under the users given")
		}
	})
}

// A space ended while a request holds the change back is managed by no
// one from then on: an admin who isn't in it renames it no more.
func TestAnEndedSpaceIsManagedByNoOneAtOnce(t *testing.T) {
	t.Parallel()
	wk, _ := heldWiki(t)
	dana := access.AsUser("dana")
	whileHeld(t, wk, func() {
		writeSpace(t, wk, "recipes", "members = alice:owns, bob:writes\nended = yes\n")
	}, func() {
		if wk.ManagesSpace(dana, "recipes") {
			t.Error("dana manages recipes, ended under the change waiting")
		}
		if err := wk.SpaceTitleOp(dana, "recipes", "Renamed"); err == nil {
			t.Error("dana renamed recipes, ended under the change waiting")
		}
	})
}

// A write refused by a change waiting alone is told why in that change's
// words: bob, lowered to viewer, that he changes nothing; recipes, ended,
// that it has ended; taken off it (and it ended too), that he reads it
// alone, as he does until the swap, not that his connection only reads,
// nor that a space he is leaving has ended.
func TestAWriteRefusedByAChangeWaitingSaysItsReason(t *testing.T) {
	t.Parallel()
	bob, recipes := access.AsUser("bob"), access.SpacePlace("recipes")
	for name, c := range map[string]struct {
		change func(*testing.T, *Wiki, string)
		want   said
	}{
		"a viewer": {func(t *testing.T, wk *Wiki, path string) {
			writeSettings(t, wk, path, userSection("alice", "")+userSection("bob", "role = viewer\n")+userSection("dana", "role = admin\n"))
		}, access.MsgReadOnly.With()},
		"ended": {func(t *testing.T, wk *Wiki, _ string) {
			writeSpace(t, wk, "recipes", "members = alice:owns, bob:writes\nended = yes\n")
		}, msgSpaceEndedClosed.With("recipes")},
		"removed": {func(t *testing.T, wk *Wiki, _ string) {
			writeSpace(t, wk, "recipes", "members = alice:owns\n")
		}, access.MsgSpaceReadsOnly.With("recipes")},
		"removed and ended": {func(t *testing.T, wk *Wiki, _ string) {
			writeSpace(t, wk, "recipes", "members = alice:owns\nended = yes\n")
		}, access.MsgSpaceReadsOnly.With("recipes")},
	} {
		wk, path := heldWiki(t)
		whileHeld(t, wk, func() { c.change(t, wk, path) }, func() {
			if got := wk.WriteRefused(bob, recipes); got.String() != c.want.String() {
				t.Errorf("%s: bob is told %q", name, got.String())
			}
		})
	}
}

// A task's files follow its place under a change waiting: bob, taken off
// recipes, uploads to a task of its list no more, while he still sees the
// files until the swap.
func TestATaskFileUploadIsRefusedAtOnceToAMemberRemoved(t *testing.T) {
	t.Parallel()
	wk, _ := heldWiki(t)
	bob := access.AsUser("bob")
	list, err := wk.CreateListOp(access.AsUser("alice"), "soups", false, false, "recipes", "")
	if err != nil {
		t.Fatal(err)
	}
	files := place.PlaceOfTask(newTestTask(t, wk, "alice", "Soup", false, "list", list).ID)
	if wk.MayUpload(bob, files) != nil {
		t.Fatal("bob doesn't upload to the task's files before the change")
	}
	whileHeld(t, wk, func() { writeSpace(t, wk, "recipes", "members = alice:owns\n") }, func() {
		if wk.MayUpload(bob, files) == nil {
			t.Error("bob, taken off recipes, uploads to a task of its list")
		}
		if !wk.Sees(files, bob) {
			t.Error("what bob reads changed before the swap")
		}
	})
}

// An admin who owns a space and is lowered while a request holds the
// change back still manages it, as an admin, but lists it no more: who
// lists is asked under the change waiting too (OwnsSpace).
func TestAnAdminOwnerLoweredListsNothingAtOnce(t *testing.T) {
	t.Parallel()
	wk, _ := heldWiki(t)
	dana := access.AsUser("dana")
	writeSpace(t, wk, "recipes", "members = dana:owns, bob:writes\n")
	if !wk.OwnsSpace(dana, "recipes") {
		t.Fatal("dana doesn't own recipes before the change")
	}
	whileHeld(t, wk, func() { writeSpace(t, wk, "recipes", "members = dana:writes, bob:owns\n") }, func() {
		if err := wk.SpaceListedOp(dana, "recipes", true); err == nil {
			t.Error("dana, lowered to writes, listed recipes under the change waiting")
		}
	})
}
