package people

import (
	"strings"
	"testing"
)

func TestParseSize(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]int64{
		"300": 300, "300 bytes": 300, "1b": 1, "512KB": 512 << 10, "25MB": 25 << 20, "25 mb": 25 << 20,
		"5GB": 5 << 30, "1.5GB": 3 << 29, "2TB": 2 << 40, " 100MB ": 100 << 20,
	} {
		if got, err := ParseSize(s); err != nil || got != want {
			t.Errorf("%q: %d, %v; want %d", s, got, err, want)
		}
	}
	for _, s := range []string{"", "MB", "0", "0.1", "-5MB", "5 PB", "5M", "lots", "1e9", "99999999TB"} {
		if got, err := ParseSize(s); err == nil {
			t.Errorf("%q: %d, want an error", s, got)
		}
	}
}

func TestValidEmail(t *testing.T) {
	t.Parallel()
	for addr, want := range map[string]bool{
		"ann@example.org": true, "a.b+c@sub.example.co.uk": true,
		"ann": false, "ann@": false, "@example.org": false, "ann@localhost": false, "Ann <ann@example.org>": false,
		"ann@example.org\r\nBcc: x@y.org": false, "ann@exa mple.org": false, "a,b@example.org": false,
		strings.Repeat("a", 250) + "@x.org": false,
	} {
		if ValidEmail(addr) != want {
			t.Errorf("ValidEmail(%q) = %v", addr, !want)
		}
	}
}

func TestHostName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Wiki.Example.org:443": "wiki.example.org", "[::1]:5000": "[::1]", "leaf.home.arpa": "leaf.home.arpa",
	} {
		if got := HostName(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}
