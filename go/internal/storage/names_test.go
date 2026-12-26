package storage

import (
	"strings"
	"testing"
)

// A plain rel is clean at the wiki's top and below it by the rule in
// full (cleanRel), so that CleanRel's short way lets nothing in: every
// string of up to four of the characters the rule knows apart, and paths
// of names a store or a file system keeps for itself.
func TestAPlainRelIsClean(t *testing.T) {
	t.Parallel()
	for rel, want := range map[string]bool{
		"a": true, "notes/Page-1_b.c": true, "git": true, "zone/x": true, "a/x.MD": true, "x-": true, "x_/y": true,
		"": false, "/a": false, "a/": false, "a//b": false, ".": false, "..": false, "a/../b": false, "a.": false, "a./b": false,
		"_x": false, "a/_x": false, "-x": false, ".git": false, "a/.zone": false, "git~1": false, "~/alice/x": false,
		"a b": false, "a:b": false, "a\\b": false, "a\nb": false, "é": false, "a\x80": false, "lost+found": false, "$RECYCLE.BIN": false,
	} {
		if got := PlainRel(rel); got != want {
			t.Errorf("PlainRel(%q) = %v", rel, got)
		}
	}
	long := strings.Repeat("n", 256)
	var each func(n int, rel string)
	each = func(n int, rel string) {
		for _, top := range []NameRules{{}, {BelowTop: true}} {
			if got, want := top.CleanRel(rel), top.cleanRel(rel); got != want {
				t.Errorf("CleanRel(%q) below the top %v = %v; the rule in full %v", rel, top.BelowTop, got, want)
			}
		}
		if n == 0 {
			return
		}
		for _, c := range []string{"a", "Z", "0", "-", "_", ".", "/", "~", " ", "\\", "\n", "\u200c", ".git", "ZONE~1", "lost+found",
			"git", "zone", "x.lock", long} {
			each(n-1, rel+c)
		}
	}
	each(4, "")
}
