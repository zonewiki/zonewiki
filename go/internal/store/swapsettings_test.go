package store

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
)

// PutInEffect has the settings in effect and the stores read again as it
// returns: a user added has the home the wiki keeps of theirs. What else a
// change does (SettingsTaken) is left to rest, run with ReloadMu let go.
func TestPutInEffectHasTheSettingsAndTheirStores(t *testing.T) {
	t.Parallel()
	st := scannedStore(t, true)
	if _, err := madeLand(t, st, "~/alice/home/p.md", "# p\n"); err != nil {
		t.Fatal(err)
	}
	with, without := st.Settings(), maps.Clone(st.Settings().Users)
	delete(without, "alice")
	st.PutInEffect(with.WithUsers(without))()
	has := func() bool { return slices.Contains(must(st.storeKeys()), "~/alice/home") }
	if has() {
		t.Fatal("no user's home is a store")
	}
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
	t.Parallel()
	st := scannedStore(t, true)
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
	st.SwapGoingNow()
	st.ReloadMu.Unlock()
	if seen[st.Settings()] {
		t.Error("a deletion put a set in effect again")
	}
}

// Who made a change is said of the look that takes that very change up,
// whoever's look it is: not of one that finds the file as it was before it,
// nor changed again since, and not of a change it was written onto and that
// wasn't in effect yet.
func TestAChangesAuthorIsItsOwn(t *testing.T) {
	for name, c := range map[string]struct {
		wrote SettingsWrote
		named bool
	}{
		"her change":             {SettingsWrote{By: "alice", From: "", Text: "locale = de\n"}, true},
		"written, not read yet":  {SettingsWrote{By: "alice", From: "locale = de\n", Text: "locale = fr\n"}, false},
		"changed again since":    {SettingsWrote{By: "alice", From: "", Text: "locale = en\n"}, false},
		"onto one not in effect": {SettingsWrote{By: "alice", From: "locale = en\n", Text: "locale = de\n"}, false},
		"a command's":            {SettingsWrote{From: "", Text: "locale = de\n"}, false},
	} {
		st := scannedStore(t, true)
		st.SettingsTaken = func(_, _ *Settings) {}
		read := func(text string) *Settings {
			f, err := people.ParseConfig(text)
			if err != nil {
				t.Fatal(err)
			}
			return must(people.LoadSettings(f))
		}
		st.PutInEffect(read(""))
		st.SettingsWrote.Store(&c.wrote)
		rest := st.PutInEffect(read("locale = de\n"))
		st.SettingsWrote.Store(&SettingsWrote{By: "bob"}) // another's begins before what else the first does ran
		log := finishStderr(t, rest)
		if !strings.Contains(log, "Change settings: locale") || strings.Contains(log, "(by") != c.named || c.named && !strings.Contains(log, "(by alice)") {
			t.Errorf("%s: the change's line: %q", name, log)
		}
	}
}

// A change's author is named once: the same change made by hand after it was
// taken up, and taken back, is no one's.
func TestAnAuthorIsNamedOnce(t *testing.T) {
	st := scannedStore(t, true)
	st.SettingsTaken = func(_, _ *Settings) {}
	st.SettingsWrote.Store(&SettingsWrote{By: "alice", From: "", Text: "locale = de\n"})
	log := finishStderr(t, func() {
		for _, text := range []string{"", "locale = de\n", "", "locale = de\n"} {
			f, err := people.ParseConfig(text)
			if err != nil {
				t.Fatal(err)
			}
			st.PutInEffect(must(people.LoadSettings(f)))()
		}
	})
	if strings.Count(log, "Change settings: locale") != 3 || strings.Count(log, "(by alice)") != 1 {
		t.Errorf("the changes' lines: %q", log)
	}
}
