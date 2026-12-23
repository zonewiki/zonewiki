package store

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
)

// PutInEffect has the settings in effect, though a request runs, and the
// stores read again as it returns: a user added has the home the wiki keeps
// of theirs. What else a change does (SettingsTaken) is left to rest, run
// with ReloadMu let go.
func TestPutInEffectHasTheSettingsAndTheirStores(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "~/alice/home/p.md", "# p\n"); err != nil {
		t.Fatal(err)
	}
	with, without := st.Settings(), maps.Clone(st.Settings().Users)
	delete(without, "alice")
	st.PutInEffect(with.WithUsers(without))()
	has := func() bool { return slices.Contains(must(st.storeKeys()), "~/alice/home") }
	if has() {
		t.Fatal("no user's home is a store")
	}
	st.BeginRequest()
	defer st.EndRequest()
	told := 0
	taken := st.SettingsTaken
	st.SettingsTaken = func(old, s *Settings) {
		told++
		if !st.ReloadMu.TryLock() {
			t.Error("told of the change with ReloadMu held")
		} else {
			st.ReloadMu.Unlock()
		}
		if taken != nil {
			taken(old, s)
		}
	}
	other, err := people.LoadSettings(nil) // of another file
	if err != nil {
		t.Fatal(err)
	}
	other = other.WithUsers(with.Users).WithSpaceBook(with.Spaces())
	st.ReloadMu.Lock()
	rest := st.PutInEffect(other)
	st.ReloadMu.Unlock()
	if st.Settings().Users["alice"] == nil || !has() {
		t.Errorf("alice in effect %v, her home a store %v", st.Settings().Users["alice"] != nil, has())
	}
	if told != 0 {
		t.Error("told of the change before rest")
	}
	if rest(); told != 1 {
		t.Errorf("told of the change %d times", told)
	}
}

// A set of settings is in effect once: one put in effect a second time, or
// taken back after another, is another set by its pointer, which what is
// kept by the settings goes by (Access.UnderOneSet).
func TestNoSettingsAreInEffectTwice(t *testing.T) {
	st := firstWriteStore(t, true)
	a, b := st.Settings(), st.Settings().WithUsers(nil)
	seen := map[*Settings]bool{a: true}
	for i, s := range []*Settings{b, a, a, b, st.Settings()} {
		st.PutInEffect(s)()
		now := st.Settings()
		if seen[now] || now == b {
			t.Errorf("change %d: a set in effect before, or the one handed in, is in effect again", i)
		}
		seen[now] = true
	}
	st.ReloadMu.Lock()
	rest := st.SwapGoingNow()
	st.ReloadMu.Unlock()
	rest()
	if seen[st.Settings()] {
		t.Error("a deletion put a set in effect again")
	}
}

// Who made a change is said of that change alone: its line names them
// though another's begins before what else the first does ran.
func TestAChangesAuthorIsItsOwn(t *testing.T) {
	st := firstWriteStore(t, true)
	st.SettingsTaken = func(_, _ *Settings) {}
	of := func(name string) *Settings {
		s, err := people.LoadSettings(nil)
		if err != nil {
			t.Fatal(err)
		}
		return s.WithUsers(map[string]*User{name: {Name: name}})
	}
	alice, bob := "alice", "bob"
	st.SettingsAuthor.Store(&alice)
	first := st.PutInEffect(of("carol"))
	st.SettingsAuthor.Store(&bob)
	log := finishStderr(t, first)
	if !strings.Contains(log, "(by alice)") || strings.Contains(log, "bob") {
		t.Errorf("the first change's line: %q", log)
	}
}
