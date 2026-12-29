package wiki_test

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A start whose .zone/sequences can't be listed (a file there, as root too)
// stops, saying so, and changes nothing: never read as "no records".
func TestAStartStopsWhereTheRecordsCantBeListed(t *testing.T) {
	dir, _ := t.TempDir(), restartGit(t)
	if out, err := spacesAwayStart(dir, "git"); err != nil {
		t.Fatalf("the first start: %v\n%s", err, out)
	}
	top := filepath.Join(dir, ".zone", "sequences")
	if err := os.WriteFile(top, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := spacesAwayFiles(t, dir)
	if out, err := spacesAwayStart(dir, "git"); err == nil || !strings.Contains(out, "mend that and start again") || !strings.Contains(out, "can't be listed") {
		t.Errorf("the start: %v, want it stopped\n%s", err, out)
	}
	if after := spacesAwayFiles(t, dir); !maps.Equal(after, before) {
		t.Errorf("the start that stopped changed files: %d, %d before", len(after), len(before))
	}
}
