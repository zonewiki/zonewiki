package spaces

import (
	"errors"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
)

// Every change made in Zonewiki is in effect as its operation returns,
// though a request runs: who sees and who writes is answered by the new
// settings.
func TestAChangeIsInEffectAsItsOperationReturns(t *testing.T) {
	t.Parallel()
	alice, bob, dana := access.AsUser("alice"), access.AsUser("bob"), access.AsUser("dana")
	edit := func(wk *spacesTestWiki, do func(f *settingsfile.File)) error {
		return wk.ChangeSettings("dana", func(f *settingsfile.File) error { do(f); return nil })
	}
	members := func(t *testing.T, wk *spacesTestWiki, text string) error {
		var ask *shared.AskError
		err := wk.SpaceMembersOp(alice, "recipes", entries(t, wk, text), "")
		if errors.As(err, &ask) {
			err = wk.SpaceMembersOp(alice, "recipes", entries(t, wk, text), ask.Digest())
		}
		return err
	}
	type want struct{ sees, writes bool }
	for name, c := range map[string]struct {
		list   string // recipes' members before
		change func(t *testing.T, wk *spacesTestWiki) error
		page   string // of whom bob is asked
		after  want
	}{
		"closed": {"alice:owns, bob:writes", func(t *testing.T, wk *spacesTestWiki) error {
			return spacesEndIt(t, wk, alice, "recipes")
		}, "recipes/soup", want{}},
		"reopened": {"alice:owns, bob:writes\nended = yes", func(t *testing.T, wk *spacesTestWiki) error {
			var ask *shared.AskError
			err := restoreLocked(wk, alice, "recipes", "")
			if errors.As(err, &ask) {
				err = restoreLocked(wk, alice, "recipes", ask.Digest())
			}
			return err
		}, "recipes/soup", want{true, true}},
		"a private space closed": {"alice:owns", func(t *testing.T, wk *spacesTestWiki) error {
			return spacesEndIt(t, wk, bob, "~bob/journal")
		}, "~/bob/journal/soup", want{}},
		"taken off": {"alice:owns, bob:writes", func(t *testing.T, wk *spacesTestWiki) error {
			return members(t, wk, "alice:owns")
		}, "recipes/soup", want{}},
		"lowered": {"alice:owns, bob:writes", func(t *testing.T, wk *spacesTestWiki) error {
			return members(t, wk, "alice:owns, bob:reads")
		}, "recipes/soup", want{true, false}},
		"added": {"alice:owns", func(t *testing.T, wk *spacesTestWiki) error {
			return members(t, wk, "alice:owns, bob:writes")
		}, "recipes/soup", want{true, true}},
		"left": {"alice:owns, bob:writes", func(_ *testing.T, wk *spacesTestWiki) error {
			return wk.LeaveSpaceOp(bob, "recipes")
		}, "recipes/soup", want{}},
		"its group left": {"alice:owns, @cooks:writes", func(_ *testing.T, wk *spacesTestWiki) error {
			return wk.LeaveGroupOp(bob, "cooks")
		}, "recipes/soup", want{}},
		"made a viewer": {"alice:owns, bob:writes", func(_ *testing.T, wk *spacesTestWiki) error {
			return edit(wk, func(f *settingsfile.File) { f.Set("bob", "role", people.RoleViewer) })
		}, "recipes/soup", want{true, false}},
		"removed": {"alice:owns, bob:writes", func(_ *testing.T, wk *spacesTestWiki) error {
			return edit(wk, func(f *settingsfile.File) { f.RemoveUser("bob") })
		}, "recipes/soup", want{}},
		"made": {"alice:owns", func(t *testing.T, wk *spacesTestWiki) error {
			_, err := wk.MakeSpaceOp(dana, "garden", "Garden", entries(t, wk, "bob:writes"))
			return err
		}, "garden/soup", want{true, true}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, _ := spacesConfig(t, userSection("alice", "")+userSection("bob", "groups = cooks\n")+
				userSection("carol", "groups = cooks\n")+userSection("dana", "role = admin\n")+"[group cooks]\nowners = carol\n")
			spacesWriteSpace(t, wk, "recipes", "members = "+c.list+"\n")
			spacesWriteSpace(t, wk, "~bob/journal", "title = Journal\n")
			if got := (want{wk.CanSee(bob, c.page), wk.CanWrite(bob, c.page)}); got == c.after {
				t.Fatalf("before the change bob sees and writes: %+v already", got)
			}
			wk.BeginRequest() // a request runs
			defer wk.EndRequest()
			if err := c.change(t, wk); err != nil {
				t.Fatal(err)
			}
			if got := (want{wk.CanSee(bob, c.page), wk.CanWrite(bob, c.page)}); got != c.after {
				t.Errorf("bob sees and writes: %+v, want %+v", got, c.after)
			}
		})
	}
}

// A user disabled is one at once: no account to sign in with, and nothing
// written in a request let in before, their own place neither.
func TestADisabledUserIsOneAsTheChangeReturns(t *testing.T) {
	t.Parallel()
	wk, _ := heldWiki(t)
	across := acrossChange(t, wk, func() {
		if err := wk.ChangeSettings("dana", func(f *settingsfile.File) error { f.Set("bob", "disabled", "yes"); return nil }); err != nil {
			t.Fatal(err)
		}
	})
	if !access.AccountGone(wk.Settings(), "bob") || wk.CanWrite(across(access.AsUser("bob")), "~/bob/home/notes") {
		t.Error("bob, disabled, can sign in, or writes in his own place")
	}
}

// A change of the settings file that another request's look took up first
// and refused is refused to who made it, not answered as made; one it took
// is made.
func TestAChangeAnotherLookRefusedIsRefused(t *testing.T) {
	t.Parallel()
	wk, path := heldWiki(t)
	before := wk.Settings()
	look := func(text string) error {
		t.Helper()
		if err := settingsfile.Write(path, text); err != nil {
			t.Fatal(err)
		}
		wk.ReloadMu.Lock()
		wk.LastLook = time.Time{}
		wk.ReloadMu.Unlock()
		wk.ReloadSettings() // another request's, between the change's write and its look
		return wk.takeSettingsNow("dana")
	}
	if err := look("locale = de\n"); err == nil || !strings.Contains(err.Error(), "names no user now") || wk.Settings() != before {
		t.Errorf("a file without users: %v", err)
	}
	if err := look("locale = de\n" + userSection("dana", "role = admin\n")); err != nil || wk.Settings().Locale != "de" {
		t.Errorf("a file another look took: %v, locale %q", err, wk.Settings().Locale)
	}
}

// Who may ask to join is asked under the settings their request was let in
// under too: a space listed only since then isn't there for that request.
func TestAnAskToJoinIsAskedUnderBothSettings(t *testing.T) {
	t.Parallel()
	const listed, not = "members = alice:owns\nlisted = yes\n", "members = alice:owns\n"
	for name, c := range map[string]struct {
		before, after string
		next          bool
	}{"listed since": {not, listed, true}, "listed no more": {listed, not, false}} {
		wk, _ := spacesConfig(t, "listed-spaces = yes\n"+userSection("alice", "")+userSection("bob", ""))
		spacesWriteSpace(t, wk, "recipes", c.before)
		bob := access.AsUser("bob")
		across := acrossChange(t, wk, func() { spacesWriteSpace(t, wk, "recipes", c.after) })
		if err := wk.AskToJoin(across(bob), "recipes"); !errors.Is(err, refusal.ErrNotFound) {
			t.Errorf("%s, across the change: %v", name, err)
		}
		if err := wk.AskToJoin(bob, "recipes"); (err == nil) != c.next {
			t.Errorf("%s, his next request: %v", name, err)
		}
	}
}

// Who managed a group manages it by its new name, and who is made an owner
// manages, in their next request, though another runs: neither is told
// that the group isn't there.
func TestARenamedGroupAndANewOwnerManageAtOnce(t *testing.T) {
	t.Parallel()
	wk, _ := spacesConfig(t, userSection("alice", "")+userSection("bob", "groups = cooks\n")+
		userSection("carol", "groups = cooks\n")+userSection("dana", "role = admin\n")+"[group cooks]\nowners = carol\n")
	wk.BeginRequest() // a request runs
	defer wk.EndRequest()
	carol, bob := access.AsUser("carol"), access.AsUser("bob")
	carol.Since = wk.Settings()
	name, err := wk.RenameGroupOp(carol, "cooks", "chefs")
	if err != nil {
		t.Fatal(err)
	}
	carol.Since = wk.Settings()
	if _, err := wk.GroupPeopleOp(carol, name, "bob, carol", "bob, carol"); err != nil {
		t.Errorf("carol, who renamed the group: %v", err)
	}
	bob.Since = wk.Settings()
	if _, err := wk.GroupPeopleOp(bob, name, "alice, bob, carol", "bob"); err != nil {
		t.Errorf("bob, just made its owner: %v", err)
	}
}
