package storage

import (
	"strings"
	"testing"
)

// Every key shape a wiki names a store by is printed and read back as it
// was; Short cuts the hash alone.
func TestVersionAtRoundTrip(t *testing.T) {
	sha := "3f2a9c1d0e4b5a6978877665544332211aabbccd"
	for _, key := range []StoreKey{"", "dev", "main", "~/alice/home", "~/alice/journal", "a-b_c.d", "x/y/z", "first-last", "~/first-last/q3"} {
		for _, id := range []Version{Version(sha), "3f2a9c1", "412"} {
			v := VersionAt{Store: key, ID: id}
			got, ok := ParseVersionAt(v.String())
			if !ok || got != v {
				t.Errorf("ParseVersionAt(%q) = %+v, %v; want %+v", v.String(), got, ok, v)
			}
		}
	}
	if s := (VersionAt{Store: "dev", ID: Version(sha)}).Short(); s != "3f2a9c1@dev" {
		t.Errorf("Short with a store: %q", s)
	}
	if s := (VersionAt{ID: Version(sha)}); s.Short() != "3f2a9c1" || s.String() != sha || s.IsZero() {
		t.Errorf("store \"\": Short %q, String %q, IsZero %v; want today's bare hash", s.Short(), s.String(), s.IsZero())
	}
	if !(VersionAt{}).IsZero() {
		t.Error("the zero VersionAt isn't IsZero")
	}
}

// The form takes nothing that could be an option, a range, a path out of
// the data folder or a second token.
func TestParseVersionAtRefuses(t *testing.T) {
	for _, text := range []string{
		"", "@dev", "3f2a9c1@", "3f2a9c1@dev@main", "3f2a9c1@/dev", "3f2a9c1@dev/", "3f2a9c1@a//b",
		"3f2a9c1@..", "3f2a9c1@dev/../main", "3f2a9c1@.", "3f2a9c1@-dev", "3f2a9c1@dev/-x", "-3f2a9c1",
		strings.Repeat("a", 65), "3f2a9c1@" + strings.Repeat("k", 256), "3f2a9c1@Dev", "3f2a9c1@d v",
		"3f2a9c1@d,v", "3f2a9c1 ", " 3f2a9c1", "3f2a9c1,4e5f6a7", "3f2a9c1@dev\n", "HEAD~1", "3f2a^",
	} {
		if v, ok := ParseVersionAt(text); ok {
			t.Errorf("ParseVersionAt(%q) = %+v; want refused", text, v)
		}
	}
	if _, ok := ParseVersionAt(strings.Repeat("a", 64) + "@" + strings.Repeat("k", 255)); !ok {
		t.Error("the longest hash and key refused")
	}
}

// Abbrev cuts a git commit's whole id (40 or 64 hex digits) to its first
// n and keeps the store; any other id (a SQLite store's number, a prefix
// already) stays whole, as does an n out of range.
func TestVersionAtAbbrevCutsAWholeGitIDAlone(t *testing.T) {
	sha1, sha256 := strings.Repeat("3f2a9c1d", 5), strings.Repeat("ab", 32)
	for _, c := range []struct {
		in   VersionAt
		n    int
		want string
	}{
		{VersionAt{ID: Version(sha1)}, 12, sha1[:12]},
		{VersionAt{Store: "dev", ID: Version(sha1)}, 12, sha1[:12] + "@dev"},
		{VersionAt{Store: "~/alice/home", ID: Version(sha256)}, 12, sha256[:12] + "@~/alice/home"},
		{VersionAt{Store: "dev", ID: "412"}, 2, "412@dev"},
		{VersionAt{ID: Version(sha1[:20])}, 12, sha1[:20]},
		{VersionAt{Store: "dev", ID: Version(sha1)}, 0, sha1 + "@dev"},
		{VersionAt{Store: "dev", ID: Version(sha1)}, 40, sha1 + "@dev"},
	} {
		if got := c.in.Abbrev(c.n).String(); got != c.want {
			t.Errorf("%v.Abbrev(%d): %q; want %q", c.in, c.n, got, c.want)
		}
	}
}
