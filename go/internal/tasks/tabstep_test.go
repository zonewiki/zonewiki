package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// tabStepWiki: mineSeedWiki's wiki with registries of before format 3,
// committed: the shared one with a list called all and #shop of labels
// and a limit, alice's with My tasks' labels opening on open, and the
// commits it lands from here on.
func tabStepWiki(t *testing.T) (*Tasks, *[]store.Commit) {
	t.Helper()
	cn, heard := mineSeedWiki(t)
	tabStepWrite(t, cn, taskmodel.SharedOwner, `{"lists": [{"name": "all"}, {"name": "shop", "labels": "Buy,Now", "limit": "3"}]}`)
	tabStepWrite(t, cn, taskmodel.UserOwner("alice"), `{"lists": [], "mine": {"labels": "Mine,Now", "view": "open"}}`)
	*heard = nil
	return cn, heard
}

// tabStepWrite: owner's registry text, written and committed by hand.
func tabStepWrite(t *testing.T, cn *Tasks, owner taskmodel.Owner, text string) {
	t.Helper()
	path := cn.TaskFiles.ListsPath(owner)
	storeByHandAt(t, cn, path, text)
	if err := storeCommit(t, cn, "", "By hand", path); err != nil {
		t.Fatal(err)
	}
}

// tabStepText: owner's registry as the store holds it.
func tabStepText(cn *Tasks, owner taskmodel.Owner) string {
	text, _ := storeRead(cn, storeRel(cn, cn.TaskFiles.ListsPath(owner)))
	return text
}

// tabStepRun: the step to format 3, full, as a start takes it.
func tabStepRun(t *testing.T, cn *Tasks) error {
	t.Helper()
	var err error
	cn.WithPagesLocked(func(ph shared.PagesHeld) { err = cn.StepToTabs(ph, true) })
	return err
}

// The step renames a list called by a kept name, gives each view its tabs
// in one quiet commit by Zonewiki per place, and a second run writes
// nothing.
func TestTabStepTakesTheWikiOverOnce(t *testing.T) {
	t.Parallel()
	cn, heard := tabStepWiki(t)
	before := len(x3Subjects(t, cn))
	if err := tabStepRun(t, cn); err != nil {
		t.Fatal(err)
	}
	main := tabStepText(cn, taskmodel.SharedOwner)
	for _, want := range []string{`{"name": "all-list", "tabs": [`, `{"name": "shop", "tabs": [`,
		`{"name": "Buy", "open": "1", "limit": "3"}`, `"all_tabs": [`} {
		if !strings.Contains(main, want) {
			t.Errorf("no %s in:\n%s", want, main)
		}
	}
	if strings.Contains(main, `"name": "all"}`) || strings.Contains(main, "labels") {
		t.Errorf("the shared registry:\n%s", main)
	}
	alice := tabStepText(cn, taskmodel.UserOwner("alice"))
	if !strings.Contains(alice, `"mine": {"view": "open"}`) || !strings.Contains(alice, `{"name": "Mine", "open": "1"}`) {
		t.Errorf("alice's registry:\n%s", alice)
	}
	subjects := x3Subjects(t, cn)
	given := 0
	for _, s := range subjects[:len(subjects)-before] {
		if s == "Zonewiki Give every task view its tabs" {
			given++
		}
	}
	if given != 2 {
		t.Errorf("the commits: %q", subjects[:len(subjects)-before])
	}
	for _, c := range (*heard)[max(0, len(*heard)-2):] { // the landings, after the rename's own
		if c.Tells || c.User != "" {
			t.Errorf("a commit that tells, or by a user: %+v", c)
		}
	}
	if err := tabStepRun(t, cn); err != nil {
		t.Fatal(err)
	}
	if len(x3Subjects(t, cn)) != len(subjects) {
		t.Errorf("a second run committed: %q", x3Subjects(t, cn)[:len(x3Subjects(t, cn))-len(subjects)])
	}
}

// A step cut off between two places' landings does the rest at the next
// run: a registry left as before is taken over, the others are left.
func TestTabStepCutOffDoesTheRest(t *testing.T) {
	t.Parallel()
	cn, _ := tabStepWiki(t)
	old := tabStepText(cn, taskmodel.UserOwner("alice"))
	if err := tabStepRun(t, cn); err != nil {
		t.Fatal(err)
	}
	main, done := tabStepText(cn, taskmodel.SharedOwner), tabStepText(cn, taskmodel.UserOwner("alice"))
	tabStepWrite(t, cn, taskmodel.UserOwner("alice"), old) // her place's landing not made
	subjects := x3Subjects(t, cn)
	if err := tabStepRun(t, cn); err != nil {
		t.Fatal(err)
	}
	if got := tabStepText(cn, taskmodel.UserOwner("alice")); got != done {
		t.Errorf("alice's registry after the rest:\n%s\nwant\n%s", got, done)
	}
	if got := tabStepText(cn, taskmodel.SharedOwner); got != main {
		t.Errorf("the shared registry changed again:\n%s", got)
	}
	if got := x3Subjects(t, cn); len(got) != len(subjects)+1 {
		t.Errorf("the rest's commits: %q", got[:len(got)-len(subjects)])
	}
}

// A registry that can't be read, or whose presence can't be told (a link
// on the way to it), stops the step before anything is written, naming
// the file: never "nothing there, go ahead".
func TestTabStepStopsOnARegistryItCantRead(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"unreadable", "link"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			cn, heard := tabStepWiki(t)
			bob := cn.TaskFiles.ListsPath(taskmodel.UserOwner("bob"))
			switch how {
			case "unreadable":
				tabStepWrite(t, cn, taskmodel.UserOwner("bob"), "{\"lists\": [\n")
			case "link":
				if store.OpenerInUse() != nil {
					t.Skip("a link on the way is the git store's")
				}
				elsewhere := t.TempDir()
				if err := os.MkdirAll(filepath.Dir(filepath.Dir(bob)), 0o777); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(elsewhere, filepath.Dir(bob)); err != nil {
					t.Skipf("no links here: %v", err)
				}
			}
			*heard = nil
			mainBefore, aliceBefore := tabStepText(cn, taskmodel.SharedOwner), tabStepText(cn, taskmodel.UserOwner("alice"))
			err := tabStepRun(t, cn)
			if err == nil || !strings.Contains(err.Error(), filepath.Base(filepath.Dir(filepath.Dir(bob)))) {
				t.Fatalf("the step went on: %v", err)
			}
			if len(*heard) != 0 || tabStepText(cn, taskmodel.UserOwner("alice")) != aliceBefore {
				t.Errorf("written before the stop: %+v", *heard)
			}
			if got := tabStepText(cn, taskmodel.SharedOwner); got != mainBefore {
				t.Errorf("the shared registry changed:\n%s", got)
			}
		})
	}
}
