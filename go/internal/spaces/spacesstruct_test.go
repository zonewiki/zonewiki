package spaces

import (
	"testing"
	"zonewiki/internal/store/storetest"
)

// testSpaces's spaces (spaces' own tests) are made by New on the content
// and news testSpaces made, so spaces read their store and mail through
// that news (a nil news would make AskToJoin panic), with their four
// hourly caps made, each to its limit (Take on a nil cap panics, and a cap
// of another limit lets more through or fewer): as the wiki's spaces are
// (the wiki's TestAWikisSpacesAreOnItsContentAndNews holds them to what
// New makes). Made with git on (storetest.GitOn), each store a listed
// repository of the format's: on a repository per space a store with no
// repository is one Zonewiki didn't make, so the tests made on it would
// check something else without saying so.
func TestTestSpacesAreOnItsContentAndNews(t *testing.T) {
	for when, made := range map[string]func() spacesTestWiki{
		"testSpaces": func() spacesTestWiki { return *testSpaces(t, nil) },
	} {
		wk := made()
		if wk.Spaces == nil {
			t.Fatalf("%s: the wiki has no spaces", when)
		}
		sps := wk.Spaces
		for what, wrong := range map[string]bool{
			"made with git on":                                 !storetest.KeptWhole() && (wk.Cfg == nil || !wk.Cfg.Caps.History),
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
