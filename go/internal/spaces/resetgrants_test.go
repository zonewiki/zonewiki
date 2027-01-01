package spaces

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/settingsfile"
)

// resetGrantsWiki: alice an admin with a share link, bob with an assistant's
// connection, a share link and a reset link alice made for him.
func resetGrantsWiki(t *testing.T) (*spacesTestWiki, *WelcomeLink) {
	t.Helper()
	wk, _ := spacesConfig(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	if _, _, err := wk.NewGrant("bob", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	for _, maker := range []string{"alice", "bob"} {
		accesstest.Share(t, wk.Access, maker, "main/a", 7)
	}
	token, err := wk.MakeLink(wk.Settings(), "reset", "bob", "", "alice")
	if err != nil {
		t.Fatal(err)
	}
	link := linkOf(t, wk, token)
	if link == nil {
		t.Fatal("no link")
	}
	return wk, link
}

// resetGrantsKept: bob's password is still the old one, his link still
// opens, so he can try again.
func resetGrantsKept(t *testing.T, wk *spacesTestWiki, link *WelcomeLink) {
	t.Helper()
	if !people.CheckPassword("bob-pw", wk.Settings().Users["bob"].PasswordHash) {
		t.Error("the password changed")
	}
	if links, _ := wk.ReadLinks(); len(links) != 1 || links[0].Hash != link.Hash {
		t.Errorf("links: %+v", links)
	}
}

// resetGrantsFiles: the two lists a reset ends bob's part of, and what the
// log says of one that can't be written. With that one shut, grants and
// shares are how many of bob's are left.
var resetGrantsFiles = map[string]struct {
	path           func(wk *spacesTestWiki) string
	says, refusal  string
	grants, shares int
}{
	"connections": {func(wk *spacesTestWiki) string { return wk.GrantsPath() },
		"ending bob's connections", "the assistants' connections couldn't be ended", 1, 0},
	"share links": {func(wk *spacesTestWiki) string { return wk.StatePath("share-links") },
		"ending bob's share links", "the share links couldn't be ended", 0, 1},
}

// A reset whose connections or share links can't be ended is refused with
// the password unchanged: else those made in the user's name (maybe by
// whoever took the account) lived on under the new one. The log says which.
// Tried again once the file can be written, it ends them.
func TestAResetThatCantEndWhatWasMadeChangesNoPassword(t *testing.T) {
	for name, c := range resetGrantsFiles {
		t.Run(name, func(t *testing.T) {
			wk, link := resetGrantsWiki(t)
			mend := resetGrantsNoWrites(t, c.path(wk))
			got := plaintest.StderrOf(t, func() {
				if _, err := wk.UseLink(link, "new-password"); err == nil {
					t.Error("the reset went through")
				}
			})
			if !strings.Contains(got, c.says) || !strings.Contains(got, c.refusal) {
				t.Errorf("log: %q", got)
			}
			resetGrantsKept(t, wk, link)
			mend()
			resetGrantsLeft(t, wk, "refused", c.grants, c.shares, 1)
			if _, err := wk.UseLink(link, "new-password"); err != nil {
				t.Fatal(err)
			}
			resetGrantsLeft(t, wk, "tried again", 0, 0, 0)
			if !people.CheckPassword("new-password", wk.Settings().Users["bob"].PasswordHash) {
				t.Error("the password didn't change")
			}
		})
	}
}

// resetGrantsLeft: so many connections, share links of bob's and welcome
// links are left, and alice's share link.
func resetGrantsLeft(t *testing.T, wk *spacesTestWiki, when string, grants, shares, links int) {
	t.Helper()
	if g, err := wk.ReadGrants(); err != nil || len(g) != grants {
		t.Errorf("%s: connections %+v, %v, want %d", when, g, err, grants)
	}
	all, err := wk.Shares()
	by := map[string]int{}
	for _, l := range all {
		by[l.By]++
	}
	if err != nil || by["bob"] != shares || by["alice"] != 1 {
		t.Errorf("%s: share links by maker %v, %v, want %d of bob's and alice's", when, by, err, shares)
	}
	if l, err := wk.ReadLinks(); err != nil || len(l) != links {
		t.Errorf("%s: links %+v, %v, want %d", when, l, err, links)
	}
}

// resetGrantsAllow: a connection for bob, allowed while old, a password's
// hash, is in effect, as a login code's exchange asks (mayStill), and a
// share link he makes then.
func resetGrantsAllow(t *testing.T, wk *spacesTestWiki, old string) {
	t.Helper()
	if _, _, err := wk.NewGrant("bob", "W", people.HashToken("w"), "client.example", access.Less{},
		func(string) bool { return wk.Settings().Users["bob"].PasswordHash == old }); err != nil {
		t.Errorf("no connection by the old password, still in effect: %v", err)
	}
	accesstest.Share(t, wk.Access, "bob", "main/b", 7)
}

// resetGrantsNoWrites: no file can be written or read at path until mend.
func resetGrantsNoWrites(t *testing.T, path string) (mend func()) {
	t.Helper()
	if err := os.Rename(path, path+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".aside", path); err != nil {
			t.Fatal(err)
		}
	}
}

// resetGrantsText: the settings file's text.
func resetGrantsText(t *testing.T, wk *spacesTestWiki) string {
	t.Helper()
	b, err := os.ReadFile(wk.Store.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// resetGrantsWrite: the settings file saved by an editor on the host,
// which takes no lock.
func resetGrantsWrite(t *testing.T, wk *spacesTestWiki, text string) {
	t.Helper()
	if err := settingsfile.Write(wk.Store.ConfigPath(), text); err != nil {
		t.Fatal(err)
	}
}

// resetGrantsInWindow: link used with new-password, and do run once its
// change is in the settings file and before the look that puts it in
// effect, which ReloadMu, held here, keeps waiting. do is handed the
// file's text before and after the change.
func resetGrantsInWindow(t *testing.T, wk *spacesTestWiki, link *WelcomeLink, do func(old, reset string)) (string, error) {
	t.Helper()
	old := resetGrantsText(t, wk)
	wk.ReloadMu.Lock()
	return resetGrantsWhile(t, wk, link, wk.ReloadMu.Unlock, func() bool { return resetGrantsText(t, wk) != old }, func() {
		// The write lets the settings' lock go after it.
		h, err := wk.LockSettings()
		if err != nil {
			t.Fatal(err)
		}
		h.Unlock()
		do(old, resetGrantsText(t, wk))
	})
}

// resetGrantsWhile: link used with new-password while the caller holds a
// lock its use waits for: do run once reached, then the lock let go. A
// sign-up link makes carol.
func resetGrantsWhile(t *testing.T, wk *spacesTestWiki, link *WelcomeLink, letGo func(), reached func() bool, do func()) (string, error) {
	t.Helper()
	type answer struct {
		hash string
		err  error
	}
	done := make(chan answer, 1)
	go func() {
		var a answer
		if link.Kind == "signup" {
			a.hash, _, a.err = wk.UseSignup(link, "carol", "new-password")
		} else {
			a.hash, a.err = wk.UseLink(link, "new-password")
		}
		done <- a
	}()
	func() {
		defer letGo()
		for end := time.Now().Add(time.Minute); !reached(); time.Sleep(time.Millisecond) {
			if len(done) > 0 || time.Now().After(end) {
				t.Error("the window was never reached")
				return
			}
		}
		do()
	}()
	a := <-done
	return a.hash, a.err
}

// A reset whose link can't be removed goes through: the link is for the
// password before, so it opens no more, and the next sweep removes it.
func TestAResetThatCantRemoveItsLinkLeavesOneThatOpensNothing(t *testing.T) {
	wk, link := resetGrantsWiki(t)
	lock := wk.linksPath() + ".lock"
	if err := os.Remove(lock); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	var err error
	got := plaintest.StderrOf(t, func() { _, err = wk.UseLink(link, "new-password") })
	if err != nil || !strings.Contains(got, "removing bob's used reset link") {
		t.Errorf("err %v, log %q", err, got)
	}
	resetGrantsLeft(t, wk, "the link stuck", 0, 0, 1)
	if _, err := wk.UseLink(link, "another-password"); err == nil {
		t.Error("the link was used twice")
	}
	if !people.CheckPassword("new-password", wk.Settings().Users["bob"].PasswordHash) {
		t.Error("the password isn't the first use's")
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := wk.EndResetConnections(); err != nil {
		t.Error(err)
	}
	resetGrantsLeft(t, wk, "mended", 0, 0, 0)
}

// The host saves the settings file between a reset's write and its look:
// the reset is refused, the old password stays in effect, and a
// connection an old login code makes meanwhile ends once the new password
// is in effect after all, with the link.
func TestAResetOverwrittenByTheHostEndsLaterConnectionsToo(t *testing.T) {
	for name, c := range map[string]struct {
		host func(old, reset string) string
		says string
	}{
		"unreadable for a moment": {func(_, reset string) string { return "[user\n" + reset }, "may have been set"},
		"saved from the old text": {func(old, _ string) string { return old + "# a note\n" }, "wasn't set"},
	} {
		t.Run(name, func(t *testing.T) {
			wk, link := resetGrantsWiki(t)
			hash, reset := wk.Settings().Users["bob"].PasswordHash, ""
			_, err := resetGrantsInWindow(t, wk, link, func(old, now string) {
				reset = now
				resetGrantsWrite(t, wk, c.host(old, now))
			})
			if err == nil || !strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), "used up") || strings.Contains(err.Error(), "line") {
				t.Errorf("the reset says %v", err)
			}
			resetGrantsKept(t, wk, link)
			resetGrantsAllow(t, wk, hash)
			resetGrantsWrite(t, wk, reset+"# mended\n")
			if err := wk.takeSettingsNow(); err != nil {
				t.Fatal(err)
			}
			if !people.CheckPassword("new-password", wk.Settings().Users["bob"].PasswordHash) {
				t.Fatal("the new password isn't in effect")
			}
			resetGrantsLeft(t, wk, "mended", 0, 0, 0)
		})
	}
}

// A reset the host's older text was saved over is tried again with the
// same link.
func TestAResetSavedOverIsTriedAgainWithItsLink(t *testing.T) {
	wk, link := resetGrantsWiki(t)
	if _, err := resetGrantsInWindow(t, wk, link, func(old, _ string) { resetGrantsWrite(t, wk, old+"# a note\n") }); err == nil {
		t.Error("said to be set")
	}
	hash, err := wk.UseLink(link, "new-password")
	if err != nil || wk.Settings().Users["bob"].PasswordHash != hash {
		t.Errorf("again: %v", err)
	}
	resetGrantsLeft(t, wk, "again", 0, 0, 0)
}

// Whom the host took out of the file at that moment is told so, and their
// connections are gone.
func TestAResetOfAUserJustRemovedByHandIsRefused(t *testing.T) {
	wk, link := resetGrantsWiki(t)
	if _, err := resetGrantsInWindow(t, wk, link, func(old, _ string) {
		resetGrantsWrite(t, wk, old[:strings.Index(old, "[user bob]")])
	}); err == nil || !strings.Contains(err.Error(), "wasn't set") {
		t.Errorf("err: %v", err)
	}
	if wk.Settings().Users["bob"] != nil {
		t.Fatal("bob is still there")
	}
	resetGrantsLeft(t, wk, "removed", 0, 0, 1)
}

// An invite the host's older text was saved over made no user: it says so,
// and still opens.
func TestAnInviteSavedOverIsRefusedAndStillOpens(t *testing.T) {
	wk, _ := resetGrantsWiki(t)
	token, err := wk.MakeLink(wk.Settings(), "invite", "carol", people.RoleEditor, "alice")
	if err != nil {
		t.Fatal(err)
	}
	link := linkOf(t, wk, token)
	if _, err := resetGrantsInWindow(t, wk, link, func(old, _ string) { resetGrantsWrite(t, wk, old+"# a note\n") }); err == nil {
		t.Error("carol was told she is a user")
	}
	if linkOf(t, wk, token) == nil {
		t.Error("the invite is gone")
	}
	if _, err := wk.UseLink(link, "new-password"); err != nil || wk.Settings().Users["carol"] == nil {
		t.Errorf("again: %v", err)
	}
	if linkOf(t, wk, token) != nil {
		t.Error("the invite, used, is still there")
	}
	resetGrantsLeft(t, wk, "the invite used", 1, 1, 1)
}

// A connection allowed, and a share link made, while the reset's password
// was written (with the old one, still in effect) are ended after the write,
// also where the link was revoked meanwhile, so no sweep finds them.
func TestWhatIsMadeDuringAResetEndsWithIt(t *testing.T) {
	for name, revoked := range map[string]bool{"link there": false, "link revoked": true} {
		t.Run(name, func(t *testing.T) {
			wk, link := resetGrantsWiki(t)
			old := wk.Settings().Users["bob"].PasswordHash
			if _, err := resetGrantsInWindow(t, wk, link, func(_, _ string) {
				resetGrantsAllow(t, wk, old)
				if revoked {
					if _, err := wk.RevokeLink("bob"); err != nil {
						t.Error(err)
					}
				}
			}); err != nil {
				t.Fatal(err)
			}
			resetGrantsLeft(t, wk, "after the reset", 0, 0, 0)
		})
	}
}

// A reset whose change another request's look took finishes it itself: that
// look's sweep may not have run yet as the reset answers.
func TestAResetDoesntWaitForAnotherLooksSweep(t *testing.T) {
	wk, link := resetGrantsWiki(t)
	wk.Store.SettingsTaken = func(_, _ *people.Settings) {}
	if _, err := wk.UseLink(link, "new-password"); err != nil {
		t.Fatal(err)
	}
	resetGrantsLeft(t, wk, "before that sweep", 0, 0, 0)
}

// One whose ending after the write fails is logged; the reset stands (its
// password is written, what was made before it ended), and its link
// is kept, opening nothing, until a sweep has ended what is left: also
// where the link's maker is an admin no longer.
func TestAFailedEndingAfterAResetIsLoggedAndMadeUpFor(t *testing.T) {
	for name, c := range resetGrantsFiles {
		t.Run(name, func(t *testing.T) {
			wk, link := resetGrantsWiki(t)
			old := wk.Settings().Users["bob"].PasswordHash
			mend, err := func() {}, error(nil)
			got := plaintest.StderrOf(t, func() {
				_, err = resetGrantsInWindow(t, wk, link, func(_, _ string) {
					resetGrantsAllow(t, wk, old)
					mend = resetGrantsNoWrites(t, c.path(wk))
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, c.says) {
				t.Errorf("log: %q", got)
			}
			if !people.CheckPassword("new-password", wk.Settings().Users["bob"].PasswordHash) {
				t.Error("the password didn't change")
			}
			if err := wk.EndResetConnections(); err == nil {
				t.Error("a sweep that ended nothing says it did")
			}
			demoted := *wk.Settings()
			demoted.Users = map[string]*people.User{"bob": wk.Settings().Users["bob"]}
			if err := wk.EndFormerAdminsLinks(wk.Settings(), &demoted); err != nil {
				t.Error(err)
			}
			if l, err := wk.ReadLinks(); err != nil || len(l) != 1 || LinkHolds(wk.Settings(), l[0]) {
				t.Errorf("links: %+v, %v", l, err)
			}
			mend()
			resetGrantsLeft(t, wk, "before the sweep", c.grants, c.shares, 1)
			if err := wk.EndResetConnections(); err != nil {
				t.Error(err)
			}
			resetGrantsLeft(t, wk, "after the sweep", 0, 0, 0)
		})
	}
}

// Links that can't be read tell the sweep nothing: it says so, and ends
// nothing.
func TestASweepThatCantReadTheLinksSaysSo(t *testing.T) {
	wk, _ := resetGrantsWiki(t)
	mend := resetGrantsNoWrites(t, wk.linksPath())
	var err error
	if got := plaintest.StderrOf(t, func() { err = wk.EndResetConnections() }); err == nil || !strings.Contains(got, "reading the links") {
		t.Errorf("err %v, log %q", err, got)
	}
	mend()
	resetGrantsLeft(t, wk, "mended", 1, 1, 1)
}

// A new link made once the new password is in effect and before the sweep
// (anyone may ask for one by mail) doesn't take the unfinished reset's
// place: the sweep ends the old password's connections and that reset's
// link, and leaves the new one, which opens; a sweep after it too.
func TestANewLinkKeepsTheRecordOfAnUnfinishedReset(t *testing.T) {
	wk, _ := resetGrantsWiki(t)
	token, taken := "", wk.Store.SettingsTaken
	wk.Store.SettingsTaken = func(old, s *people.Settings) {
		for range 2 { // the second takes the first's place, not the record's
			var err error
			if token, err = wk.MakeLink(s, "reset", "bob", "", ""); err != nil {
				t.Error(err)
			}
		}
		resetGrantsLeft(t, wk, "before the sweep", 1, 1, 2)
		taken(old, s)
	}
	// As a reset stopped after its write left it, seen by a later look.
	f, err := people.ReadConfigFile(wk.Store.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	f.Set("bob", "password", people.HashPassword("new-password"))
	resetGrantsWrite(t, wk, f.Text())
	if err := wk.takeSettingsNow(); err != nil {
		t.Fatal(err)
	}
	for _, when := range []string{"after the sweep", "after a late sweep"} {
		resetGrantsLeft(t, wk, when, 0, 0, 1)
		if linkOf(t, wk, token) == nil {
			t.Error(when + ": the new link doesn't open")
		}
		if err := wk.EndResetConnections(); err != nil {
			t.Error(err)
		}
	}
}

// A password changed the ordinary way ends the user's connections and
// share links only while a reset link for them is open; theirs alone.
func TestAnOrdinaryNewPasswordEndsWhatWasMadeOnlyWithAnOpenResetLink(t *testing.T) {
	for name, c := range map[string]struct {
		before func(t *testing.T, wk *spacesTestWiki)
		grants int
		shares int
	}{
		"a link open": {func(*testing.T, *spacesTestWiki) {}, 1, 0},
		"none": {func(t *testing.T, wk *spacesTestWiki) {
			if _, err := wk.RevokeLink("bob"); err != nil {
				t.Fatal(err)
			}
		}, 2, 1},
		"one expired": {func(_ *testing.T, wk *spacesTestWiki) {
			wk.Clock = func() time.Time { return time.Now().Add(resetLifetime + time.Minute) }
		}, 2, 1},
	} {
		t.Run(name, func(t *testing.T) {
			wk, _ := resetGrantsWiki(t)
			if _, _, err := wk.NewGrant("alice", "A", people.HashToken("a"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
				t.Fatal(err)
			}
			c.before(t, wk)
			if err := wk.ChangeSettings("bob", func(f *settingsfile.File) error {
				f.Set("bob", "password", people.HashPassword("bobs-own"))
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			resetGrantsLeft(t, wk, "after the change", c.grants, c.shares, 0)
		})
	}
}

// A reset refused because the settings changed between its read and its
// write says to try again, and its link still opens for that.
func TestAResetRefusedByAMovedFileSaysToTryAgain(t *testing.T) {
	wk, link := resetGrantsWiki(t)
	h, err := wk.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	ended := func() bool {
		b, err := os.ReadFile(wk.GrantsPath())
		return err == nil && !strings.Contains(string(b), `"bob"`)
	}
	_, err = resetGrantsWhile(t, wk, link, h.Unlock, ended, func() {
		resetGrantsWrite(t, wk, resetGrantsText(t, wk)+"# changed meanwhile\n")
	})
	if err == nil || !strings.Contains(err.Error(), "wasn't set") || !strings.Contains(err.Error(), "Try again") {
		t.Errorf("err: %v", err)
	}
	resetGrantsKept(t, wk, link)
	if _, err := wk.UseLink(link, "new-password"); err != nil {
		t.Errorf("again: %v", err)
	}
}

// A link's use refused by the settings says the password wasn't saved only
// where the change was taken back: where the reload refused it and the
// take-back failed too, it may be in the file. Why is for the log: whoever
// has the link needn't be an admin.
func TestALinkRefusedSaysWhetherThePasswordMayBeSet(t *testing.T) {
	for name, c := range map[string]struct {
		kind string
		err  error
		says string
	}{
		"taken back":       {"reset", &SettingsRefused{errors.New("naming")}, "couldn't be saved"},
		"take-back failed": {"reset", fmt.Errorf("refused (naming), %w", takeBackFailed{errors.New("changed since")}), "may have been set"},
		"settings moved":   {"reset", fmt.Errorf("not changed: %w. Try again.", errSettingsMoved), "the password wasn't set"},
		"sign-up, moved":   {"signup", fmt.Errorf("not changed: %w. Try again.", errSettingsMoved), "your account wasn't made"},
	} {
		t.Run(name, func(t *testing.T) {
			var err error
			got := plaintest.StderrOf(t, func() { err = linkRefused(&WelcomeLink{Kind: c.kind, User: "bob"}, c.err) })
			if !strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), "naming") || !strings.Contains(got, c.err.Error()) {
				t.Errorf("says %q, log %q", err, got)
			}
		})
	}
}
