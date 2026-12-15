package spaces

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
)

// A changed space's file is taken up at the next look of a request,
// between requests, without the settings file read again: a settings file
// with an error meanwhile keeps the settings from before and holds no
// space's change back.
func TestASpacesFileIsTakenUpBetweenRequests(t *testing.T) {
	t.Parallel()
	wk, path := spacesConfig(t, "[user frank]\npassword = "+people.HashPassword("pw")+"\n")
	p := wk.StatePath(people.SpaceFilesDir, "recipes")
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte("members = frank\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if wk.Access.Sees(access.SpacePlace("recipes"), access.AsUser("frank")) {
		t.Fatal("taken up before a look")
	}
	if err := os.WriteFile(path, []byte("not a setting\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := wk.Settings()
	wk.BeginRequest()
	wk.Spaces.ReloadSettings()
	if wk.Settings() != before || wk.Access.Sees(access.SpacePlace("recipes"), access.AsUser("frank")) {
		t.Error("a change in effect while a request runs")
	}
	wk.EndRequest()
	if !wk.Access.Sees(access.SpacePlace("recipes"), access.AsUser("frank")) || wk.SettingsError() == "" || wk.Settings().Users["frank"] == nil {
		t.Errorf("after the request: frank in it %v, the settings' error %q", wk.Access.Sees(access.SpacePlace("recipes"), access.AsUser("frank")), wk.SettingsError())
	}
	if !wk.Settings().SameFile(before) {
		t.Error("the settings file was read again")
	}
}
