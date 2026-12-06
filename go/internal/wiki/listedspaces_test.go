package wiki_test

import (
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

// listed-spaces is on unless set to no; a value that is neither is the
// file's error, and leaves it off.
func TestListedSpacesSetting(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{"": true, "listed-spaces = yes\n": true, "listed-spaces = no\n": false,
		"listed-spaces = 0\n": false, "listed-spaces =\n": true} {
		f, err := wiki.ParseConfig(text)
		if err != nil {
			t.Fatal(err)
		}
		s, err := wiki.LoadSettings(f)
		if err != nil || s.ListedSpaces != want {
			t.Errorf("%q: %v, %v", text, s.ListedSpaces, err)
		}
	}
	f, _ := wiki.ParseConfig("listed-spaces = sometimes\n")
	if _, err := wiki.LoadSettings(f); err == nil || !strings.Contains(err.Error(), "listed-spaces = sometimes isn't yes or no") {
		t.Errorf("sometimes: %v", err)
	}
	if (&wiki.Settings{}).ListedSpaces {
		t.Error("settings not read list spaces")
	}
}
