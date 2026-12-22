package access

import (
	"os"
	"path/filepath"
	"testing"
)

// Where spaces/ can't be listed (a store that can't be opened, a folder
// that is a file), StraySpaces and StrayPrivate say so, in whichever
// store the wiki is kept: the start says it couldn't look, never "none
// stray".
func TestStrayFoldersCantBeListedIsAnError(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	// No space's or user's stores: stray folders put by hand in whichever
	// store keeps the pages.
	for _, rel := range []string{"nobody/x.md", "~/carol/home/c.md"} {
		accessByHand(t, ac, rel, ptr("# X\n"))
	}
	if got, err := ac.StraySpaces(); err != nil || len(got) != 1 {
		t.Fatalf("StraySpaces before: %v %v", got, err)
	}
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ac.Cfg.Data = notDir
	if got, err := ac.StraySpaces(); err == nil {
		t.Errorf("StraySpaces: none stray, %v", got)
	}
	if got, err := ac.StrayPrivate(); err == nil {
		t.Errorf("StrayPrivate: none stray, %v", got)
	}
}
