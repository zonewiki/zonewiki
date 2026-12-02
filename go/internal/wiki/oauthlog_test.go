package wiki

import (
	"slices"
	"strings"
	"testing"
)

func TestOAuthLogSetting(t *testing.T) {
	for text, want := range map[string]bool{"": false, "oauth-log = yes\n": true, "oauth-log = no\n": false, "oauth-log = 1\n": true} {
		f, err := ParseConfig(text)
		if err != nil {
			t.Fatal(err)
		}
		s, err := LoadSettings(f)
		if err != nil || s.OAuthLog != want {
			t.Errorf("%q: %v, %v", text, s.OAuthLog, err)
		}
	}
	f, _ := ParseConfig("oauth-log = sometimes\n")
	if _, err := LoadSettings(f); err == nil || !strings.Contains(err.Error(), "line 1: oauth-log = sometimes isn't yes or no") {
		t.Errorf("sometimes: %v", err)
	}
	on, _ := ParseConfig("oauth-log = yes\n")
	off, _ := ParseConfig("")
	a, _ := LoadSettings(off)
	b, _ := LoadSettings(on)
	if got := SettingsChange(a, b); got != "Change settings: oauth-log" {
		t.Errorf("change: %q", got)
	}
	if !slices.Contains(HostKeys, "oauth-log") {
		t.Error("oauth-log is the host's: an import leaves it out")
	}
}
