package wiki_test

import (
	"strings"
	"testing"
	"zonewiki/internal/people"
)

func TestValidEmail(t *testing.T) {
	t.Parallel()
	for addr, want := range map[string]bool{
		"ann@example.org": true, "a.b+c@sub.example.co.uk": true,
		"ann": false, "ann@": false, "@example.org": false, "ann@localhost": false, "Ann <ann@example.org>": false,
		"ann@example.org\r\nBcc: x@y.org": false, "ann@exa mple.org": false, "a,b@example.org": false,
		strings.Repeat("a", 250) + "@x.org": false,
	} {
		if people.ValidEmail(addr) != want {
			t.Errorf("ValidEmail(%q) = %v", addr, !want)
		}
	}
}
