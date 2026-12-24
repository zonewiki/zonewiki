package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/store"
)

// TestStartRefusesCutAdopt: a start, with --init too, and a host command's
// taking of the folder refuse while 0.9.0's journal of an adopt is there,
// whatever it holds, and leave it, its stage and its archive as they are:
// the folder in the archive may be the only copy, and a space made at its
// key and deleted for good would take it along. A .zone that can't be
// looked into refuses too, never "none there".
func TestStartRefusesCutAdopt(t *testing.T) {
	for _, c := range []struct{ name, journal, want string }{
		{"in its switch", `{"key":"dev","step":"switch"}`, "with Zonewiki 0.9.0, run zonewiki space adopt again with that key"},
		{"in its stage", `{"key":"dev","step":"stage"}`, "the entries (each with a +) and the title that file says"},
		{"damaged", "{", "with Zonewiki 0.9.0"},
		{"none", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := testWiki(t, nil)
			zone := store.StateDirIn(wk.Store.Cfg.Data)
			kept := filepath.Join(zone, "archive", "adopted", "dev-1790000000", "page.md")
			if err := os.MkdirAll(filepath.Dir(kept), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(kept, []byte("only here\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if c.journal != "" {
				putFile(t, wk, ".zone/adopt.json", []byte(c.journal))
			}
			refusedAs := func(what string, err error) {
				t.Helper()
				if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
					t.Errorf("%s: %v, want %q", what, err, c.want)
				}
			}
			taken := wk.Store.TakeFolder(wk.Store.Cfg)
			refusedAs("a host command", taken)
			refusedAs("the start", wk.startRefusal(taken))
			init := *wk.Store.Cfg
			init.Init = true
			_ = wk.Store.TakeFolder(&init)
			refusedAs("the start with --init", wk.Store.InitFolder(func(string) (bool, bool) { return false, false }))
			if _, err := os.Stat(kept); err != nil {
				t.Errorf("the folder in the archive: %v", err)
			}
		})
	}
}
