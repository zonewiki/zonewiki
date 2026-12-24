package shared

import (
	"context"
	"strings"
	"testing"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store/storetest"
)

// An entry a listing of the pages skips is named in the log once, not on
// every request that lists the pages (review B4.3a1 r2 L4).
func TestPageThereSkipIsLoggedOnce(t *testing.T) {
	storetest.OnDiskOnly(t, "an entry the disk can't show (no permission, a link loop, a socket)")
	cn := testShared(t, map[string]string{"main/a": "# A\n"})
	pageThereSocket(t, cn, "main/pagethere-once.md")
	first := plaintest.StderrOf(t, func() { (&Req{}).PageFiles(cn); (&Req{}).ListedStats(cn) })
	again := plaintest.StderrOf(t, func() { (&Req{}).PageFiles(cn); (&Req{}).ListedStats(cn) })
	if strings.Count(first, "pagethere-once.md") != 1 || strings.Contains(again, "pagethere-once.md") {
		t.Errorf("logged first %q, then %q", first, again)
	}
}

// PageInStore asks for the page a slug names once cleaned, as ReadPage
// does: "x/../a" is the page a (review B4.3a2 r1 L5).
func TestPageThereCleansTheSlug(t *testing.T) {
	cn := testShared(t, map[string]string{"main/a": "# A\n"})
	for _, slug := range []string{"main/x/../a", "main/./a", "main/a/"} {
		if there, err := cn.PageInStore(context.Background(), slug); !there || err != nil {
			t.Errorf("%q: there %v, %v", slug, there, err)
		}
	}
}
