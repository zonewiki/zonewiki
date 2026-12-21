package reformat

import (
	"path"
	"testing"

	"zonewiki/internal/store"
)

// StateKept carries over every entry of the old .zone but the stage's
// own, the format file (the switch writes its own), the journal, archive/, index/ and the lock files at its top.
func TestReformatStateKept(t *testing.T) {
	for _, c := range []struct {
		name string
		dir  bool
		want bool
	}{
		{"config", false, true},
		{"spaces", true, true},
		{"spaces/dev.json", false, true},
		{"watch/alice.json", false, true},
		{"aside/x.lock", false, true},
		{store.FormatStageDirName, true, false},
		{store.FormatStageDirName + "/new/main/a.md", false, false},
		{"archive", true, false},
		{"index/pages.db", false, false},
		{store.FormatJournalName, false, false},
		{path.Base(store.FormatPathIn(".")), false, false},
		{"format.lock", false, false},
		{"config.lock", false, false},
	} {
		if got := StateKept(c.name, c.dir); got != c.want {
			t.Errorf("StateKept(%q, %v) = %v", c.name, c.dir, got)
		}
	}
}
