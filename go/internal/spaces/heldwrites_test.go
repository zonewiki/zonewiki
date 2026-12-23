package spaces

import (
	"os"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/tasks"

	"zonewiki/internal/taskmodel"
)

// heldWiki: alice owns the space recipes and bob writes there, dana is an
// admin; the settings file's path, to change it.
func heldWiki(t *testing.T) (*spacesTestWiki, string) {
	t.Helper()
	wk, path := spacesConfig(t, userSection("alice", "")+userSection("bob", "")+userSection("dana", "role = admin\n"))
	spacesWriteSpace(t, wk, "recipes", "members = alice:owns, bob:writes\n")
	return wk, path
}

// userSection: the settings file's section of the user name, with more.
func userSection(name, more string) string {
	return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
}

// acrossChange: change is made and in effect as this returns, whatever
// runs; across gives an asker of a request let in before it (Asker.Since).
func acrossChange(t *testing.T, wk *spacesTestWiki, change func()) (across func(access.Asker) access.Asker) {
	t.Helper()
	before := wk.Settings()
	change()
	if wk.Settings() == before {
		t.Fatal("the change isn't in effect")
	}
	return func(user access.Asker) access.Asker {
		user.Since = before
		return user
	}
}

// writeSettings: the settings file is text, read as a running Zonewiki
// reads it.
func writeSettings(t *testing.T, wk *spacesTestWiki, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := wk.reloadSettings(); err != nil {
		t.Fatal(err)
	}
}

// A change that takes a write from someone holds at once, for a request
// running across it as for their next one: lowered to
// read in a space, removed from it, the space ended or its file broken,
// their role lowered to viewer, their account removed or disabled (then
// nowhere, their own place neither). A page, a task, a task's files and an
// upload are each refused, and who isn't in the space any more reads
// nothing of it.
func TestAWriteIsRefusedAtOnceByAChange(t *testing.T) {
	t.Parallel()
	bob := access.AsUser("bob")
	page := place.SpaceStores.SpaceFolder("recipes") + "/soup"
	recipes := access.SpacePlace("recipes")
	for name, change := range map[string]func(*testing.T, *spacesTestWiki, string){
		"lowered to read": func(t *testing.T, wk *spacesTestWiki, _ string) {
			spacesWriteSpace(t, wk, "recipes", "members = alice:owns, bob:reads\n")
		},
		"removed": func(t *testing.T, wk *spacesTestWiki, _ string) {
			spacesWriteSpace(t, wk, "recipes", "members = alice:owns\n")
		},
		"ended": func(t *testing.T, wk *spacesTestWiki, _ string) {
			spacesWriteSpace(t, wk, "recipes", "members = alice:owns, bob:writes\nended = yes\n")
		},
		"broken": func(t *testing.T, wk *spacesTestWiki, _ string) {
			spacesWriteSpace(t, wk, "recipes", "members = alice:owns, bob:writes\n[x\n")
		},
		"a viewer": func(t *testing.T, wk *spacesTestWiki, path string) {
			writeSettings(t, wk, path, userSection("alice", "")+userSection("bob", "role = viewer\n"))
		},
		"deleted": func(t *testing.T, wk *spacesTestWiki, path string) {
			writeSettings(t, wk, path, userSection("alice", ""))
		},
		"disabled": func(t *testing.T, wk *spacesTestWiki, path string) {
			writeSettings(t, wk, path, userSection("alice", "")+userSection("bob", "disabled = yes\n"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, path := heldWiki(t)
			if !wk.CanWrite(bob, page) || wk.MayWriteTasksAt(bob, recipes) != nil {
				t.Fatal("bob doesn't write in recipes before the change")
			}
			refused := func(bob access.Asker) {
				t.Helper()
				if wk.CanWrite(bob, page) {
					t.Error("bob writes a page of recipes")
				}
				if wk.MayWriteTasksAt(bob, recipes) == nil || wk.MayWriteTaskFiles(bob, taskmodel.SpaceOwner("recipes")) == nil {
					t.Error("bob writes the tasks of recipes")
				}
				if wk.MayUpload(bob, recipes) == nil {
					t.Error("bob uploads to recipes")
				}
				if gone := name == "deleted" || name == "disabled"; gone && (wk.CanWrite(bob, "main/soup") || wk.CanWrite(bob, layouttest.Own("bob", "notes"))) {
					t.Error("bob, whose account went, writes in the main space or his own")
				}
			}
			across := acrossChange(t, wk, func() { change(t, wk, path) })
			refused(across(bob))
			if wk.CanWrite(bob, page) || wk.MayWriteTasksAt(bob, recipes) == nil {
				t.Error("bob writes in recipes in his next request")
			}
			reads := name == "lowered to read" || name == "a viewer"
			if wk.CanSee(bob, page) != reads || wk.CanSee(across(bob), page) != reads {
				t.Errorf("bob reads recipes: %v, not %v at once", !reads, reads)
			}
		})
	}
}

// Who was a viewer and is raised writes from their next request on, not in
// one running across the change; an admin demoted writes the wiki's guide
// and passes the admin's gates no more in either, and a viewer is capped
// in both too (CapRefused).
func TestARaiseIsForTheNextRequestAndADemotionForAll(t *testing.T) {
	t.Parallel()
	wk, path := spacesConfig(t, userSection("alice", "")+userSection("bob", "role = viewer\n")+userSection("dana", "role = admin\n"))
	bob, dana := access.AsUser("bob"), access.AsUser("dana")
	if wk.CanWrite(bob, "main/soup") || !wk.CanWrite(dana, "main/"+access.GuideSlug) || !wk.AdminWrites(dana) {
		t.Fatal("before the change: bob writes, or dana doesn't")
	}
	across := acrossChange(t, wk, func() {
		writeSettings(t, wk, path, userSection("alice", "role = viewer\n")+userSection("bob", "")+userSection("dana", ""))
	})
	if wk.CanWrite(across(bob), "main/soup") {
		t.Error("bob writes in a request let in before he was raised")
	}
	if !wk.CanWrite(bob, "main/soup") {
		t.Error("bob doesn't write in his next request")
	}
	for _, let := range []func(access.Asker) access.Asker{across, func(user access.Asker) access.Asker { return user }} {
		if wk.CanWrite(let(dana), "main/"+access.GuideSlug) || wk.AdminWrites(let(dana)) {
			t.Error("dana writes the guide or passes the admin's gates")
		}
		if wk.MayWriteTasks(let(access.AsUser("alice"))) == nil {
			t.Error("alice, a viewer now, writes tasks")
		}
	}
}

// A write is asked once where its request was let in under the settings in
// effect, twice where a change came since.
func TestAWriteIsAskedOnceWhereNoChangeCame(t *testing.T) {
	t.Parallel()
	wk, path := heldWiki(t)
	asks := 0
	count := func(access.Asker) bool { asks++; return true }
	bob := access.AsUser("bob")
	bob.Since = wk.Settings()
	wk.UnderBoth(bob, count)
	if asks != 1 {
		t.Errorf("asked %d times with no change", asks)
	}
	across := acrossChange(t, wk, func() { writeSettings(t, wk, path, userSection("bob", "")) })
	asks = 0
	wk.UnderBoth(across(bob), count)
	if asks != 2 {
		t.Errorf("asked %d times across a change", asks)
	}
}

// An owner lowered to writes owns nothing from then on, in a request
// running across it neither: no list of the space to manage, no task to delete
// for good, no comment of another's to remove (OwnsTasksAt), and the space
// not to manage either.
func TestAnOwnerLoweredOwnsNothingAtOnce(t *testing.T) {
	t.Parallel()
	wk, _ := heldWiki(t)
	alice, recipes := access.AsUser("alice"), access.SpacePlace("recipes")
	if !wk.OwnsTasksAt(alice, recipes) {
		t.Fatal("alice doesn't own recipes' tasks before the change")
	}
	across := acrossChange(t, wk, func() { spacesWriteSpace(t, wk, "recipes", "members = alice:writes, bob:owns\n") })
	for _, alice := range []access.Asker{alice, across(alice)} {
		if wk.OwnsTasksAt(alice, recipes) {
			t.Error("alice, lowered to writes, still owns the tasks and lists of recipes")
		}
		if wk.ManagesSpace(alice, "recipes") {
			t.Error("alice, lowered to writes, still manages recipes")
		}
		if err := wk.SpaceListedOp(alice, "recipes", true); err == nil || wk.OwnsSpace(alice, "recipes") {
			t.Errorf("alice, lowered to writes, still lists recipes: %v", err)
		}
	}
	if bob := access.AsUser("bob"); wk.OwnsSpace(across(bob), "recipes") || !wk.OwnsSpace(bob, "recipes") {
		t.Error("bob, made an owner, owns recipes in a request let in before, or not in his next one")
	}
}

// Listing turned off holds at once: no space is listed, and its owner marks
// it listed no more, in a request running across the change neither.
func TestListingTurnedOffHoldsAtOnce(t *testing.T) {
	t.Parallel()
	wk, path := heldWiki(t)
	alice := access.AsUser("alice")
	spacesWriteSpace(t, wk, "recipes", "members = alice:owns, bob:writes\nlisted = yes\n")
	if !wk.ListingOn() || !wk.OwnsSpace(alice, "recipes") {
		t.Fatal("listing is off, or alice doesn't own recipes, before the change")
	}
	across := acrossChange(t, wk, func() {
		writeSettings(t, wk, path, "listed-spaces = no\n"+userSection("alice", "")+userSection("bob", "")+userSection("dana", "role = admin\n"))
	})
	if wk.ListingOn() {
		t.Error("listing is on after the change")
	}
	if err := wk.SpaceListedOp(across(alice), "recipes", false); err == nil {
		t.Error("alice unlisted recipes with listing off")
	}
}

// A wiki given users while a request runs: another's task for good and
// another's comment are asked under the users from then on, where alice
// owns nothing.
func TestADeletionIsAskedUnderTheUsersGivenAtOnce(t *testing.T) {
	t.Parallel()
	wk, path := spacesConfig(t, "")
	alice := access.AsUser("alice")
	task := &access.Task{Owner: taskmodel.SharedOwner(), CreatedBy: "bob"}
	comment := tasks.Comment{By: "bob"}
	alice = acrossChange(t, wk, func() { writeSettings(t, wk, path, userSection("alice", "")+userSection("bob", "")) })(alice)
	if wk.MayDeleteTask(alice, task) {
		t.Error("alice deletes bob's task for good under the users given")
	}
	if wk.MayChangeComment(alice, task, comment, true) {
		t.Error("alice deletes bob's comment under the users given")
	}
}

// A space closed is managed by no one from then on, in a request running
// across it neither: an admin who isn't in it renames it no more.
func TestAnEndedSpaceIsManagedByNoOneAtOnce(t *testing.T) {
	t.Parallel()
	wk, _ := heldWiki(t)
	dana := access.AsUser("dana")
	dana = acrossChange(t, wk, func() {
		spacesWriteSpace(t, wk, "recipes", "members = alice:owns, bob:writes\nended = yes\n")
	})(dana)
	if wk.ManagesSpace(dana, "recipes") {
		t.Error("dana manages recipes, ended")
	}
	if err := wk.SpaceTitleOp(dana, "recipes", "Renamed"); err == nil {
		t.Error("dana renamed recipes, ended")
	}
}

// A write refused by a change its request runs across is told why in that
// change's words: bob, lowered to viewer, that he changes nothing; recipes, ended,
// that it has ended; taken off it (and it ended too), that he reads it
// alone, as he did when let in, not that his connection only reads,
// nor that a space he is leaving has ended.
func TestAWriteRefusedByAChangeSaysItsReason(t *testing.T) {
	t.Parallel()
	bob, recipes := access.AsUser("bob"), access.SpacePlace("recipes")
	for name, c := range map[string]struct {
		change func(*testing.T, *spacesTestWiki, string)
		want   said
	}{
		"a viewer": {func(t *testing.T, wk *spacesTestWiki, path string) {
			writeSettings(t, wk, path, userSection("alice", "")+userSection("bob", "role = viewer\n")+userSection("dana", "role = admin\n"))
		}, access.MsgReadOnly.With()},
		"ended": {func(t *testing.T, wk *spacesTestWiki, _ string) {
			spacesWriteSpace(t, wk, "recipes", "members = alice:owns, bob:writes\nended = yes\n")
		}, access.MsgSpaceReadsOnly.With("recipes")}, // not that it is closed: only who may reopen it is told
		"removed": {func(t *testing.T, wk *spacesTestWiki, _ string) {
			spacesWriteSpace(t, wk, "recipes", "members = alice:owns\n")
		}, access.MsgSpaceReadsOnly.With("recipes")},
		"removed and ended": {func(t *testing.T, wk *spacesTestWiki, _ string) {
			spacesWriteSpace(t, wk, "recipes", "members = alice:owns\nended = yes\n")
		}, access.MsgSpaceReadsOnly.With("recipes")},
	} {
		wk, path := heldWiki(t)
		across := acrossChange(t, wk, func() { c.change(t, wk, path) })
		if got := wk.WriteRefused(across(bob), recipes); got.String() != c.want.String() {
			t.Errorf("%s: bob is told %q", name, got.String())
		}
	}
}

// An admin who owns a space and is lowered still manages it, as an admin,
// but lists it no more, in a request running across the change neither
// (OwnsSpace).
func TestAnAdminOwnerLoweredListsNothingAtOnce(t *testing.T) {
	t.Parallel()
	wk, _ := heldWiki(t)
	dana := access.AsUser("dana")
	spacesWriteSpace(t, wk, "recipes", "members = dana:owns, bob:writes\n")
	if !wk.OwnsSpace(dana, "recipes") {
		t.Fatal("dana doesn't own recipes before the change")
	}
	dana = acrossChange(t, wk, func() { spacesWriteSpace(t, wk, "recipes", "members = dana:writes, bob:owns\n") })(dana)
	if err := wk.SpaceListedOp(dana, "recipes", true); err == nil {
		t.Error("dana, lowered to writes, listed recipes")
	}
}
