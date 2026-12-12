package wiki

import (
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// A wiki's spaces are made on the wiki's own Content and News, NewWiki's
// and NewWikiIn's alike, so spaces read the store NewWikiIn swaps in and
// mail through the wiki's news (a nil news would make AskToJoin panic),
// with their four hourly caps made, each to its limit (Take on a nil cap
// panics, and a cap of another limit lets more through or fewer).
// testSpaces's spaces (spaces' own tests) are held to the same, and to
// being made without git, as testWiki's wiki is: with git on, a sign-up's
// check also reads the history (userNameHasHistory), and the tests made on
// it would check something else without saying so.
func TestAWikisSpacesAreOnItsContentAndNews(t *testing.T) {
	ofWiki := func(wk *Wiki) spacesTestWiki {
		return spacesTestWiki{Content: wk.Content, News: wk.News, Spaces: wk.Spaces}
	}
	for when, made := range map[string]func() spacesTestWiki{
		"new":         func() spacesTestWiki { return ofWiki(NewWiki()) },
		"of a folder": func() spacesTestWiki { return ofWiki(testWiki(t, nil)) },
		"testSpaces":  func() spacesTestWiki { return *testSpaces(t, nil) },
	} {
		wk := made()
		if wk.Spaces == nil {
			t.Fatalf("%s: the wiki has no spaces", when)
		}
		sps := wk.Spaces
		for what, wrong := range map[string]bool{
			"made without git":                                 wk.Cfg != nil && wk.Cfg.GitEnabled,
			"on the wiki's Content":                            sps.Content != wk.Content,
			"on the wiki's Store":                              sps.Store != wk.Content.Store,
			"on the wiki's News":                               sps.news == nil || sps.news != wk.News,
			"capping sign-ups per client at signupsPerClient":  sps.SignupsByClient == nil || sps.SignupsByClient.limit != signupsPerClient,
			"capping sign-ups in all at signupsPerHour":        sps.SignupsInAll == nil || sps.SignupsInAll.limit != signupsPerHour,
			"capping reset asks per client at resetsPerClient": sps.ResetsByClient == nil || sps.ResetsByClient.limit != resetsPerClient,
			"capping an admin's links at LinksPerHour":         sps.linksMade == nil || sps.linksMade.limit != LinksPerHour,
		} {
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
	if _, err := wk.MakeLink(wk.Settings(), "invite", "carol", people.RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
	if links, _ := wk.ReadLinks(); len(links) != 1 {
		t.Fatalf("links before: %+v", links)
	}
	if err := wk.ChangeSettings("bob", func(f *settingsfile.File) error {
		f.Set("alice", "role", people.RoleEditor)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if wk.Settings().IsAdmin("alice") {
		t.Fatal("alice is still admin in the settings in effect")
	}
	if links, _ := wk.ReadLinks(); len(links) != 0 {
		t.Errorf("a former admin's links left: %+v", links)
	}
}
