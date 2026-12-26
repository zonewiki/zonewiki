package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A folder without a format file whose main/ holds a history not on
// .zone/repos (the person's own, or no list at all) is told what --init
// tells of it (move the .git out, or move the folder out and adopt it),
// never to write 4 into the format file, which would serve their repository
// as main's; one Zonewiki listed is told to write 4. A main/ history found
// off the list in a wiki with its format file (foreignRepoErr) is told
// what leads somewhere there: the list back from a backup, or main/ out
// and the wiki's own back; never --init's words (--init skips a wiki
// with the file) nor `zonewiki space adopt main`, which adopt refuses.
func TestForeignMainWordsWithoutFormat(t *testing.T) {
	t.Parallel()
	foreign := initForeignMain(filepath.Join("/w", "main")).Error()
	for _, listed := range []bool{false, true} {
		data := t.TempDir()
		for _, dir := range []string{filepath.Join(data, "main", ".git"), filepath.Join(data, ".zone")} {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if listed {
			reposListedIn(t, data, "main")
		}
		got := formatMissing(data, "main", nil).Error()
		writeFour := strings.Contains(got, "write 4 into")
		if listed != writeFour || !listed && !strings.Contains(got, "move "+filepath.Join(data, "main")+"/.git out") {
			t.Errorf("main/.git listed %v: %s", listed, got)
		}
	}
	got := foreignRepoErr("main", filepath.Join("/w", "main")).Error()
	if strings.Contains(got, "adopt main") || strings.Contains(got, "--init") || got == foreign ||
		!strings.Contains(got, "from a backup") {
		t.Errorf("main off the list, the format file there: %s", got)
	}
	if got := foreignRepoErr("dev", "/w/dev").Error(); !strings.Contains(got, "zonewiki space adopt THAT-FOLDER dev") {
		t.Errorf("dev off the list: %s", got)
	}
}

// A folder without a format file whose .zone/repos can't be read
// (malformed, or no file to read) beside a store's history is told so,
// as the list's reader says it: never to write 4, nor that the history
// is the person's own, since whose it is can't be told.
func TestForeignMainWordsListUnreadable(t *testing.T) {
	t.Parallel()
	for _, list := range []string{"malformed", "folder"} {
		data := t.TempDir()
		for _, dir := range []string{filepath.Join(data, "main", ".git"), filepath.Join(data, ".zone")} {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		var err error
		if list == "malformed" {
			err = os.WriteFile(reposListPath(data), []byte("main\n"), 0o600)
		} else {
			err = os.Mkdir(reposListPath(data), 0o700)
		}
		if err != nil {
			t.Fatal(err)
		}
		got := formatMissing(data, "main", nil).Error()
		if !strings.Contains(got, ".zone/"+ReposListName) || !strings.Contains(got, "can't be told") ||
			strings.Contains(got, "write 4 into") || strings.Contains(got, ".git out") {
			t.Errorf("the list %s: %s", list, got)
		}
	}
}
