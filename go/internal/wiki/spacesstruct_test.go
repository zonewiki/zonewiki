package wiki

import (
	"reflect"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/spaces"
)

// A wiki's spaces are made, NewWiki's and NewWikiIn's alike,
// with their four hourly caps made, each to the limit spaces.New gives it
// (Take on a nil cap panics, and a cap of another limit lets more through
// or fewer; spaces' TestTestSpacesAreOnItsContentAndNews holds New's
// limits to spaces' constants; TestEveryLayerHoldsTheOneStore holds that
// they are on the wiki's Content and News). The limits are spaces' own,
// read here by reflection. Made without git, as testWiki's wiki is:
// with git on, a sign-up's check also reads the history
// (userNameHasHistory), and the tests made on it would check something
// else without saying so.
func TestAWikisSpacesAreCapped(t *testing.T) {
	for when, made := range map[string]func() *Wiki{"new": NewWiki, "of a folder": func() *Wiki { return testWiki(t, nil) }} {
		wk := made()
		if wk.Spaces == nil {
			t.Fatalf("%s: the wiki has no spaces", when)
		}
		own := reflect.ValueOf(wk.Spaces).Elem()
		fresh := reflect.ValueOf(spaces.New(wk.Content, wk.News)).Elem()
		limit := func(sps reflect.Value, field string) int64 { // -1: no cap made
			if c := sps.FieldByName(field); !c.IsNil() {
				return c.Elem().FieldByName("limit").Int()
			}
			return -1
		}
		wrongs := map[string]bool{
			"made without git": wk.Store.Cfg != nil && wk.Store.Cfg.Caps.History,
		}
		for _, field := range []string{"SignupsByClient", "SignupsInAll", "ResetsByClient", "linksMade"} {
			wrongs["capping "+field+" as spaces.New does"] = limit(own, field) < 0 || limit(own, field) != limit(fresh, field)
		}
		for what, wrong := range wrongs {
			if wrong {
				t.Errorf("%s: the wiki's spaces aren't %s", when, what)
			}
		}
	}
}

// A settings change made through spaces' own ChangeSettings on a wiki
// NewWiki made (as the Users tab's demotion is) ends the links the
// demoted admin made: the change reaches start's settingsTaken through
// the store's hook, which reaches spaces' EndFormerAdminsLinks through
// the wiki's Spaces. A hook bound to a promoted spaces method before
// NewWiki made Spaces would bind a nil one.
func TestChangeSettingsEndsAFormerAdminsLinks(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n")
	if _, err := wk.Spaces.MakeLink(wk.Store.Settings(), "invite", "carol", people.RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
	if links, _ := wk.Spaces.ReadLinks(); len(links) != 1 {
		t.Fatalf("links before: %+v", links)
	}
	if err := wk.Spaces.ChangeSettings("bob", func(f *settingsfile.File) error {
		f.Set("alice", "role", people.RoleEditor)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if wk.Store.Settings().IsAdmin("alice") {
		t.Fatal("alice is still admin in the settings in effect")
	}
	if links, _ := wk.Spaces.ReadLinks(); len(links) != 0 {
		t.Errorf("a former admin's links left: %+v", links)
	}
}
