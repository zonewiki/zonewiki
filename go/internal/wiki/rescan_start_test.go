package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// The start reads the stores of a wiki kept in a repository per space
// once its settings are in effect (StartStores), and a first scan that
// fails stops it, saying why: here a listed space whose folder is a
// file. Never served as a wiki without that space.
func TestRescanStartRefusedOnFirstScanFailure(t *testing.T) {
	dir := t.TempDir()
	for rel, text := range map[string]string{
		store.FormatFileName:        "4\n",
		people.SpaceFileName("dev"): "title = Dev\n",
		"dev":                       "not a folder\n",
		"main/.git/HEAD":            "ref: refs/heads/main\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	out, err := startKindChildRun(dir)
	if err == nil || !strings.Contains(out, "is no folder") {
		t.Errorf("start: %v, %q; want it refused, saying dev is no folder", err, out)
	}
}
