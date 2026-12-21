package access

// A space's file read as its people's: an archived that can't be read, and
// an ended space's task files in its past (tests moved from the wiki's
// spaceops_test.go).

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
)

// movedGitOpsAccess, a copy of the wiki tests' gitOpsWiki: opsAccess with
// git, garden's page committed.
func movedGitOpsAccess(t *testing.T) *Access {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	ac := opsAccess(t)
	storetest.GitOn(t, ac.Store, "garden")
	beds := "# P\n" // as opsAccess wrote it
	accessLandTexts(t, ac, "alice", "Save", map[string]*string{"garden/beds.md": &beds})
	return ac
}

// A space's file whose archived can't be read is no one's, as any file
// that can't be read: no one sees or writes there.
func TestAnArchivedThatCantBeReadOpensNothing(t *testing.T) {
	t.Parallel()
	ac := opsAccess(t)
	writeSpace(t, ac, "garden", "members = alice:owns, bob:writes\narchived = maybe\n")
	for _, u := range []Asker{AsUser("alice"), AsUser("bob")} {
		if p := SpacePlace("garden"); ac.Sees(p, u) || ac.Writes(p, u) {
			t.Errorf("%s is in it", u.Name)
		}
	}
}

// An ended space's task files are closed in its past
// (spaces/<name>/_tasks/): its members read them while it is open, not
// once it is ended. What the history holds in groups/<name>/_tasks/ is
// read as any main-space path, not the space's: the end changes nothing
// of it.
func TestAnEndedSpacesTaskFilesAreClosedInItsPast(t *testing.T) {
	t.Parallel()
	ac := movedGitOpsAccess(t)
	const id = "d9a38915-4ade-4ed2-a753-cba3d8032aff"
	files := []string{"garden/_tasks/tasks.json", "garden/_tasks/files/" + id + "/a.txt"}
	mainFiles := []string{"main/groups/garden/_tasks/tasks.json", "main/groups/garden/_tasks/files/" + id + "/a.txt"}
	bob := AsUser("bob")
	before := map[string]bool{}
	for _, rel := range mainFiles {
		before[rel] = ac.CanSeeInHistory(bob, rel)
	}
	for _, ended := range []bool{false, true} {
		text := "title = The garden\nmembers = alice:owns, bob:writes\n"
		if ended {
			text += "ended = true\n"
		}
		writeSpace(t, ac, "garden", text)
		for _, rel := range files {
			if got := ac.CanSeeInHistory(bob, rel); got == ended {
				t.Errorf("ended %v: bob sees %s in the history: %v", ended, rel, got)
			}
		}
		for _, rel := range mainFiles {
			if got := ac.CanSeeInHistory(bob, rel); got != before[rel] {
				t.Errorf("ended %v: bob sees %s in the history: %v, before the space's file %v", ended, rel, got, before[rel])
			}
		}
	}
}

// An _assets or _tasks in a space's folder that is no real folder (a
// file, or a link made on the host) isn't passed over as the folder is:
// the pages after it still count, so the space isn't taken for empty.
func TestAnEndCountsThePagesPastAnAssetsThatIsNoFolder(t *testing.T) {
	accessOnDiskOnly(t, "a file or link at _assets' or _tasks' name only a disk has")
	t.Parallel()
	for _, name := range []string{"_assets", taskfiles.DirName} {
		for _, kind := range []string{"file", "link"} {
			ac := opsAccess(t)
			storetest.GitOn(t, ac.Store, "garden") // garden's hand-made folder, a listed store
			at := filepath.Join(ac.Cfg.Data, "garden", name)
			if kind == "file" {
				putTestFile(t, ac, "garden/"+name, "not a folder")
			} else if err := os.Symlink(t.TempDir(), at); err != nil {
				t.Fatal(err)
			}
			if _, holds, _ := ac.FolderHolds("garden"); !holds {
				t.Errorf("%s as a %s: beds.md isn't counted", name, kind)
			}
		}
	}
}
