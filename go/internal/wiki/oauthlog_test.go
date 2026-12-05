package wiki_test

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

func TestOAuthLogSetting(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{"": false, "oauth-log = yes\n": true, "oauth-log = no\n": false, "oauth-log = 1\n": true} {
		f, err := wiki.ParseConfig(text)
		if err != nil {
			t.Fatal(err)
		}
		s, err := wiki.LoadSettings(f)
		if err != nil || s.OAuthLog != want {
			t.Errorf("%q: %v, %v", text, s.OAuthLog, err)
		}
	}
	f, _ := wiki.ParseConfig("oauth-log = sometimes\n")
	if _, err := wiki.LoadSettings(f); err == nil || !strings.Contains(err.Error(), "line 1: oauth-log = sometimes isn't yes or no") {
		t.Errorf("sometimes: %v", err)
	}
	on, _ := wiki.ParseConfig("oauth-log = yes\n")
	off, _ := wiki.ParseConfig("")
	a, _ := wiki.LoadSettings(off)
	b, _ := wiki.LoadSettings(on)
	if got := wiki.SettingsChange(a, b); got != "Change settings: oauth-log" {
		t.Errorf("change: %q", got)
	}
	if !slices.Contains(wiki.HostKeys, "oauth-log") {
		t.Error("oauth-log is the host's: an import leaves it out")
	}
}
