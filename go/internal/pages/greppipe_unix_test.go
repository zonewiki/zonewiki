//go:build unix

package pages

import (
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"zonewiki/internal/store/storetest"
)

// An entry that is no page (a pipe named as one) takes no hit away and
// refuses no grep, directly in a space's folder as below it, with git's
// grep and with Go's.
func TestGrepPassesOverAPipe(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("only a wiki kept as files on disk has a pipe")
	}
	cn := grepStoresWiki(t, map[string]string{"main/a.md": "needle\n", "main/in/b.md": "needle\n"})
	for _, pipe := range []string{"main/pipe.md", "main/in/pipe.md"} {
		if err := syscall.Mkfifo(filepath.Join(cn.Cfg.Data, filepath.FromSlash(pipe)), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, git := range []bool{true, false} {
			cn.Cfg.Caps.History = git
			if got, want := grepSeenSlugs(t, cn, "bob"), []string{"main/a", "main/in/b"}; !slices.Equal(got, want) {
				t.Errorf("past %s, git %v: bob's grep hits %q, want %q", pipe, git, got, want)
			}
		}
	}
}
