package wiki_test

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
)

func TestOAuthLogSetting(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{"": false, "oauth-log = yes\n": true, "oauth-log = no\n": false, "oauth-log = 1\n": true} {
		f, err := people.ParseConfig(text)
		if err != nil {
			t.Fatal(err)
		}
		s, err := people.LoadSettings(f)
		if err != nil || s.OAuthLog != want {
			t.Errorf("%q: %v, %v", text, s.OAuthLog, err)
		}
	}
	f, _ := people.ParseConfig("oauth-log = sometimes\n")
	if _, err := people.LoadSettings(f); err == nil || !strings.Contains(err.Error(), "line 1: oauth-log = sometimes isn't yes or no") {
		t.Errorf("sometimes: %v", err)
	}
	on, _ := people.ParseConfig("oauth-log = yes\n")
	off, _ := people.ParseConfig("")
	a, _ := people.LoadSettings(off)
	b, _ := people.LoadSettings(on)
	if got := people.SettingsChange(a, b); got != "Change settings: oauth-log" {
		t.Errorf("change: %q", got)
	}
	if !slices.Contains(people.HostKeys, "oauth-log") {
		t.Error("oauth-log is the host's: an import leaves it out")
	}
}
