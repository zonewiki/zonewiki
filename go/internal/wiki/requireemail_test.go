package wiki_test

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// require-email without mail: the start and a reload take it (only the
// running Zonewiki knows whether it has mail, and NeedsEmail holds no one
// then), and a change of a file that has it on goes through.
func TestRequireEmailWithoutMail(t *testing.T) {
	dir := t.TempDir()
	if err := settingsfile.Write(filepath.Join(dir, ".zone", "config"), "require-email = yes\n"); err != nil {
		t.Fatal(err)
	}
	if _, s, err := wiki.NewWiki().Store.LoadConfig(func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }); err != nil || !s.RequireEmail {
		t.Errorf("start without mail: %v", err)
	}

	wk, path := wikitest.ConfigWiki(t, "locale = de\n")
	wikitest.Rewrite(t, path, "locale = de\nrequire-email = yes\n")
	wk.Spaces.ReloadSettings()
	if !wk.Store.Settings().RequireEmail || wk.Store.SettingsError() != "" {
		t.Fatalf("reload without mail: %q", wk.Store.SettingsError())
	}
	if err := wk.Spaces.ChangeSettings("", func(f *settingsfile.File) error { f.Set("", "locale", "fr"); return nil }); err != nil {
		t.Errorf("another change beside it without mail: %v", err)
	}
	if s := wk.Store.Settings(); s.Locale != "fr" || !s.RequireEmail {
		t.Errorf("another change beside it without mail: %q %v", s.Locale, s.RequireEmail)
	}
}
