package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/settingsfile"
)

// A wiki NewWiki makes has its hooks SettingsTaken and HomesMade: the calls
// aren't nil-guarded (tookRest, MakeStores), so a wiki without them would
// panic at the first change of the settings rather than keep a gone user's
// connections or a former admin's links.
func TestSettingsTakenIsSetByNewWiki(t *testing.T) {
	if st := NewWiki().Store; st.SettingsTaken == nil || st.HomesMade == nil {
		t.Fatal("NewWiki left a hook of the store nil")
	}
}

// A tag the admin just made noshare hides its page from the moment the
// new settings are in place: the noshare answers are kept by the settings
// they were judged by, not until settingsTaken ends gone users'
// connections, else a page asked meanwhile (here: as the sweep reads the connections, whose expiry asks
// the wiki's clock) was answered from an entry the old tags judged, and
// shown in sharing mode. The change kicks the morning's mail too.
func TestANewNoshareTagHidesItsPageBeforeTheConnectionsSweep(t *testing.T) {
	alice := "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n"
	wk, _ := configWiki(t, "noshare = #other\n"+alice)
	if _, _, err := wk.Access.NewGrant("alice", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "main", "p.md"), []byte("---\ntags: [hush]\n---\n# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if wk.Pages.IsNoshare("main/p") { // judged by the old tags, and kept
		t.Fatal("p noshare under the old tags")
	}
	asked, shown := 0, 0
	plaintest.Set(t, &wk.Store.Clock, func() time.Time {
		if wk.Store.Settings().NoshareTags["hush"] {
			asked++
			if !wk.Pages.IsNoshare("main/p") {
				shown++
			}
		}
		return time.Now()
	})
	wk.newsHooks.Kicked() // a kick from before, if any
	if err := wk.Spaces.ChangeSettings("alice", func(f *settingsfile.File) error { f.Set("", "noshare", "#other, #hush"); return nil }); err != nil {
		t.Fatal(err)
	}
	if !wk.newsHooks.Kicked() {
		t.Error("the morning's mail wasn't told to look again")
	}
	if asked == 0 {
		t.Fatal("the clock was never asked under the new settings: the test sees nothing")
	}
	if shown != 0 {
		t.Errorf("p was for sharing %d of %d times under the new tags", shown, asked)
	}
	if !wk.Pages.IsNoshare("main/p") {
		t.Error("p for sharing after the change")
	}
}

// Nor is a page asked between the swap and settingsTaken (tookRest
// tells git of a new remote first, two git calls) answered by the old
// tags: no hook has to run for them to go.
func TestANewNoshareTagHidesItsPageBeforeSettingsTaken(t *testing.T) {
	alice := "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n"
	wk, _ := configWiki(t, "noshare = #other\n"+alice)
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "main", "p.md"), []byte("---\ntags: [hush]\n---\n# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if wk.Pages.IsNoshare("main/p") { // judged by the old tags, and kept
		t.Fatal("p noshare under the old tags")
	}
	taken, asked, shown := wk.Store.SettingsTaken, 0, 0
	plaintest.Set(t, &wk.Store.SettingsTaken, func(old, s *Settings) {
		if s.NoshareTags["hush"] {
			asked++
			if !wk.Pages.IsNoshare("main/p") {
				shown++
			}
		}
		taken(old, s)
	})
	if err := wk.Spaces.ChangeSettings("alice", func(f *settingsfile.File) error { f.Set("", "noshare", "#other, #hush"); return nil }); err != nil {
		t.Fatal(err)
	}
	if asked != 1 {
		t.Fatalf("settingsTaken saw the new tags %d times, not once: the test sees nothing", asked)
	}
	if shown != 0 {
		t.Error("p was for sharing before settingsTaken ran, under the new tags")
	}
}
