//go:build faultpoints

package wiki

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// moveKillFiles: what each kind of move takes from dev to ops, by a mark
// in the text of each file (or its bytes) that no other file has.
var moveKillFiles = map[string][]string{
	"list":   {"Task on the list", "bytes of the task's file"},
	"page":   {"Text of the page"},
	"folder": {"Text of the first", "Text of the second"},
}

// A list (its task has a file), a page and a folder moved from dev to
// ops by Zonewiki's own doors, killed at each write, durable write and
// commit of the move in turn (the fault matrix's build, each run a
// process of its own), then started: everything it takes is in dev alone
// or in ops alone, never in both, each repository clean and no intent
// left. The same where that start is killed too, at each of its writes
// and commits in turn, and a second one follows.
func TestMoveKilledAtEachWriteIsBeforeOrAfterAtTheNextStart(t *testing.T) {
	if do := os.Getenv("MOVE_KILL_DO"); do != "" {
		moveKillRun(t, do)
		return
	}
	wk := namingWiki(t, true)
	wk.Settle()
	seeded := wk.Store.Cfg.Data
	if out, err := moveKillProcess(seeded, "seed", ""); err != nil {
		t.Fatalf("the seed: %v\n%s", err, out)
	}
	for _, kind := range []string{"list", "page", "folder"} {
		t.Run(kind, func(t *testing.T) {
			for _, step := range []string{"write", "durable", "commit"} {
				n := 1
				for ; moveKillAt(t, seeded, kind, step, n); n++ {
					if n > 60 {
						t.Fatal("a move with more than 60 writes: the loop doesn't end")
					}
				}
				if n == 1 {
					t.Errorf("no kill at a %s: the sweep tests nothing there", step)
				}
			}
		})
	}
}

// moveKillEdits: what each kind of move has edited at its old place while
// its first part is half placed: the text, on the page (none: a task's
// title), and a file of ops its first part writes, which a folder in its
// place keeps a start from judging.
var moveKillEdits = map[string]struct{ text, page, hinder string }{
	"list":   {"Task on the list", "", "ops/_tasks/lists.json"},
	"page":   {"Text of the page", "dev/plan", "ops/links.md"},
	"folder": {"Text of the second", "dev/f/two", "ops/links.md"},
}

// A move killed at each write before its first commit and at that commit,
// and what it takes edited at the old place before a start can finish it:
// by hand while Zonewiki is stopped, or in Zonewiki after a start that
// couldn't judge the first part and kept the intent. The start then leaves
// everything at the old place, whole and with the edit, whatever copies
// lie in the new one, and no intent. So too, edited by hand, a list killed
// after that commit with nothing written at the old place yet: its
// lists.json is to change before the list's files go. (A page's old file
// is all that is to go there: edited after that commit, it is kept as left.)
func TestMoveKilledThenItsOldPlaceEditedStaysThere(t *testing.T) {
	wk := namingWiki(t, true)
	wk.Settle()
	seeded := wk.Store.Cfg.Data
	if out, err := moveKillProcess(seeded, "seed", ""); err != nil {
		t.Fatalf("the seed: %v\n%s", err, out)
	}
	commits := func(dir string) string { return moveKillCommits(t, dir) }
	for _, kind := range []string{"list", "page", "folder"} {
		t.Run(kind, func(t *testing.T) {
			after := 0
			for n := 0; ; n++ {
				at := "write:" + strconv.Itoa(n)
				if n == 0 { // the first part whole, not committed
					at = "commit:1"
				}
				killed := t.TempDir()
				moveKillCopy(t, seeded, killed)
				out, err := moveKillProcess(killed, kind, at+":kill")
				if !strings.Contains(out, "fault point ") {
					t.Fatalf("%s not reached: %v\n%s", at, err, out)
				}
				ways := []string{"by hand", "in Zonewiki"}
				if commits(killed) != commits(seeded) {
					if n < 3 {
						t.Errorf("%s is after the first commit, want a kill with its part half placed", at)
					}
					if !maps.Equal(moveKillSpace(t, killed, "dev"), moveKillSpace(t, seeded, "dev")) || kind != "list" {
						if after == 0 && kind == "list" {
							t.Error("no kill of a list between the first commit and the first write at the old place")
						}
						return
					}
					after++
					ways = ways[:1]
				}
				for _, way := range ways {
					dir := t.TempDir()
					moveKillCopy(t, killed, dir)
					if way == "by hand" {
						moveKillEditByHand(t, dir, moveKillEdits[kind].text)
					} else {
						moveKillInside(t, dir, kind, "edit")
					}
					out, err := moveKillProcess(dir, "lists", "")
					if err != nil {
						t.Fatalf("killed at %s, edited %s, the start: %v\n%s", at, way, err, out)
					}
					moveKillLookEdited(t, dir, kind, out, fmt.Sprintf("killed at %s, edited %s", at, way))
				}
			}
		})
	}
}

// moveKillCommits: how many commits ops has in the wiki in dir.
func moveKillCommits(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", filepath.Join(dir, "ops"), "rev-list", "--count", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// moveKillSpace: moveKillTexts of space in the wiki in dir, by their names
// in it.
func moveKillSpace(t *testing.T, dir, space string) map[string]string {
	t.Helper()
	texts := map[string]string{}
	for path, b := range moveKillTexts(t, filepath.Join(dir, space)) {
		texts[strings.TrimPrefix(path, filepath.Join(dir, space))] = b
	}
	return texts
}

// A move of a page or a folder killed at each write before its first
// commit and at that commit, and its page, or one of the folder's, deleted
// at the old place before a start can finish it: by hand, or in Zonewiki
// after a start that kept the intent. The start puts nothing more: the
// deleted page doesn't come up in the new space, and no intent is left.
func TestMoveKilledThenItsOldPageDeletedPutsNothing(t *testing.T) {
	wk := namingWiki(t, true)
	wk.Settle()
	seeded := wk.Store.Cfg.Data
	if out, err := moveKillProcess(seeded, "seed", ""); err != nil {
		t.Fatalf("the seed: %v\n%s", err, out)
	}
	for kind, page := range map[string]string{"page": "dev/plan.md", "folder": "dev/f/two.md"} {
		half := 0
		for n := 0; ; n++ {
			at := "write:" + strconv.Itoa(n)
			if n == 0 { // the first part whole, not committed
				at = "commit:1"
			}
			killed := t.TempDir()
			moveKillCopy(t, seeded, killed)
			if out, err := moveKillProcess(killed, kind, at+":kill"); !strings.Contains(out, "fault point ") {
				t.Fatalf("%s not reached: %v\n%s", at, err, out)
			}
			if moveKillCommits(t, killed) != moveKillCommits(t, seeded) {
				break
			}
			if maps.Equal(moveKillSpace(t, killed, "ops"), moveKillSpace(t, seeded, "ops")) {
				continue // nothing placed yet
			}
			half++
			for _, way := range []string{"by hand", "in Zonewiki"} {
				t.Run(kind+" "+at+" "+way, func(t *testing.T) { moveKillDeleted(t, killed, kind, page, way) })
			}
		}
		if half < 2 {
			t.Errorf("%s: %d kills with its first part placed, want one half placed and one whole", kind, half)
		}
	}
}

// moveKillDeleted: a copy of the wiki in killed with page deleted at the
// old place, by hand or in Zonewiki (way), then started: neither space's
// files nor ops' history changed by the start, and no intent.
func moveKillDeleted(t *testing.T, killed, kind, page, way string) {
	dir := t.TempDir()
	moveKillCopy(t, killed, dir)
	if way == "by hand" {
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(page))); err != nil {
			t.Fatal(err)
		}
	} else {
		moveKillInside(t, dir, kind, "delete")
	}
	dev, ops, commits := moveKillSpace(t, dir, "dev"), moveKillSpace(t, dir, "ops"), moveKillCommits(t, dir)
	if out, err := moveKillProcess(dir, "start", ""); err != nil {
		t.Fatalf("the start: %v\n%s", err, out)
	}
	if !maps.Equal(moveKillSpace(t, dir, "dev"), dev) || !maps.Equal(moveKillSpace(t, dir, "ops"), ops) || moveKillCommits(t, dir) != commits {
		t.Errorf("the start changed dev to %v, ops to %v, or committed there", moveKillSpace(t, dir, "dev"), moveKillSpace(t, dir, "ops"))
	}
	if es, err := os.ReadDir(filepath.Join(dir, ".zone", "sequences")); len(es) > 0 || err != nil && !os.IsNotExist(err) {
		t.Errorf("intents %v, %v; want none", es, err)
	}
}

// A list moved, killed after its first commit, and its new space closed by
// hand before the start: both spaces keep it whole, and no record keeps
// the old list from being deleted or the new space from being reopened.
func TestMoveKilledThenItsNewSpaceClosedCanBeSettled(t *testing.T) {
	wk := namingWiki(t, true)
	wk.Settle()
	dir := wk.Store.Cfg.Data
	if out, err := moveKillProcess(dir, "seed", ""); err != nil {
		t.Fatalf("the seed: %v\n%s", err, out)
	}
	dev := moveKillSpace(t, dir, "dev")
	if out, err := moveKillProcess(dir, "list", "commit:2:kill"); !strings.Contains(out, "fault point ") {
		t.Fatalf("commit:2 not reached: %v\n%s", err, out)
	}
	// killed at dev's own commit, its lists.json is written: as it was
	if err := os.WriteFile(filepath.Join(dir, "dev", "_tasks", "lists.json"), []byte(dev["/_tasks/lists.json"]), 0o666); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, ".zone", "spaces", "ops")
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(text, "\nended = yes\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := moveKillProcess(dir, "settle", ""); err != nil {
		t.Fatalf("settling it: %v\n%s", err, out)
	}
	if got := moveKillSpace(t, dir, "ops")["/_tasks/lists/board/tasks.json"]; !strings.Contains(got, "Task on the list") {
		t.Errorf("ops' copy of the list holds %q, want it whole after dev's was deleted", got)
	}
}

// moveKillEditByHand: text, in a file of dev in the wiki in dir, with
// ", edited" after it.
func moveKillEditByHand(t *testing.T, dir, text string) {
	t.Helper()
	edited := 0
	for path, b := range moveKillTexts(t, filepath.Join(dir, "dev")) {
		if strings.Contains(b, text) {
			edited++
			if err := os.WriteFile(path, []byte(strings.Replace(b, text, text+", edited", 1)), 0o666); err != nil {
				t.Fatal(err)
			}
		}
	}
	if edited != 1 {
		t.Fatalf("%q edited in %d files, want one", text, edited)
	}
}

// moveKillInside: the wiki in dir started while a folder lies where the
// move kind's first part writes a file, what it moves edited or deleted in
// it (does, moveKillRun's word), then the folder taken away again. An open
// intent is still there after.
func moveKillInside(t *testing.T, dir, kind, does string) {
	t.Helper()
	intents := func() int {
		es, _ := os.ReadDir(filepath.Join(dir, ".zone", "sequences"))
		return len(es)
	}
	open := intents()
	file, away := filepath.Join(dir, filepath.FromSlash(moveKillEdits[kind].hinder)), filepath.Join(t.TempDir(), "away")
	had := os.Rename(file, away) == nil
	if err := os.MkdirAll(file, 0o777); err != nil {
		t.Fatal(err)
	}
	if out, err := moveKillProcess(dir, does+" "+kind, ""); err != nil {
		t.Fatalf("the change in Zonewiki: %v\n%s", err, out)
	}
	if n := intents(); n != open {
		t.Fatalf("%d intents after the start that couldn't judge, %d before", n, open)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if had {
		if err := os.Rename(away, file); err != nil {
			t.Fatal(err)
		}
	}
}

// moveKillLookEdited: the wiki in dir holds all kind moves in dev, with the
// edit, which ops has no copy of; its list, which out says (moveKillRun's
// lists), with both tasks; no intent. when says after what.
func moveKillLookEdited(t *testing.T, dir, kind, out, when string) {
	t.Helper()
	all := func(space string) string {
		return strings.Join(slices.Sorted(maps.Values(moveKillTexts(t, filepath.Join(dir, space)))), "\n")
	}
	dev, edited := all("dev"), moveKillEdits[kind].text+", edited"
	for _, mark := range append(slices.Clone(moveKillFiles[kind]), edited) {
		if !strings.Contains(dev, mark) {
			t.Errorf("%s: dev lost %q", when, mark)
		}
	}
	if strings.Contains(all("ops"), edited) {
		t.Errorf("%s: ops holds the edit", when)
	}
	if want := "dev holds: board: Second on the list, Task on the list, edited;"; kind == "list" && !strings.Contains(out, want) {
		t.Errorf("%s: want %q in\n%s", when, want, out)
	}
	if es, err := os.ReadDir(filepath.Join(dir, ".zone", "sequences")); len(es) > 0 || err != nil && !os.IsNotExist(err) {
		t.Errorf("%s: intents %v, %v; want none", when, es, err)
	}
}

// moveKillTexts: the files under dir, .git and the temp files of a write
// cut off aside (no reader is shown them), by their paths.
func moveKillTexts(t *testing.T, dir string) map[string]string {
	t.Helper()
	texts := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case e.IsDir() && e.Name() == ".git":
			return filepath.SkipDir
		case e.IsDir() || atomicfile.IsTemp(e.Name()):
			return nil
		}
		b, err := os.ReadFile(path)
		texts[path] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return texts
}

// A list renamed inside its space, killed at each write and commit in
// turn: after the next start its two tasks are on it, each once, under the
// name lists.json has, whichever of the two names comes first in the
// folder (the kill may leave the tasks in the files of both).
func TestMoveKilledRenamingAListKeepsItWhole(t *testing.T) {
	wk := namingWiki(t, true)
	wk.Settle()
	seeded := wk.Store.Cfg.Data
	if out, err := moveKillProcess(seeded, "seed", ""); err != nil {
		t.Fatalf("the seed: %v\n%s", err, out)
	}
	for _, c := range [][2]string{{"write", "renamed"}, {"write", "ahead"}, {"commit", "renamed"}} {
		step, name := c[0], c[1]
		for n := 1; ; n++ {
			dir := t.TempDir()
			moveKillCopy(t, seeded, dir)
			out, err := moveKillProcess(dir, "rename "+name, step+":"+strconv.Itoa(n)+":kill")
			reached := strings.Contains(out, "fault point "+step)
			if !reached && err != nil {
				t.Fatalf("%s %d not reached, and the rename failed: %v\n%s", step, n, err, out)
			}
			out, err = moveKillProcess(dir, "lists", "")
			if err != nil {
				t.Fatalf("killed at %s %d, the start: %v\n%s", step, n, err, out)
			}
			_, held, _ := strings.Cut(out, "dev holds: ")
			held, _, _ = strings.Cut(held, "\n")
			const tasks = " Second on the list, Task on the list;"
			if held != "board:"+tasks && held != name+":"+tasks || !reached && held != name+":"+tasks {
				t.Errorf("%s, killed at %s %d (%v): dev holds %q, want both tasks on one list", name, step, n, reached, held)
			}
			if left, err := exec.Command("git", "-C", filepath.Join(dir, "dev"), "status", "--porcelain").Output(); err != nil || len(left) > 0 {
				t.Errorf("%s, killed at %s %d: dev's repository: %q, %v; want it clean", name, step, n, left, err)
			}
			if !reached {
				if n == 1 {
					t.Errorf("no kill at a %s: the sweep tests nothing there", step)
				}
				break
			}
		}
	}
}

// moveKillLists: dev's lists, each with the titles of its open tasks as
// its files hold them, a task on a list dev doesn't have under "?" and
// that list's name.
func moveKillLists(wk *Wiki, alice access.Asker) string {
	dev := taskmodel.SpaceOwner("dev")
	on := map[string][]string{}
	for _, l := range wk.Tasks.TaskFiles.ReadLists(dev).Lists {
		on[l.Name] = nil
	}
	for _, x := range wk.Tasks.TaskFiles.Open(alice) {
		if x.Owner != dev {
			continue
		}
		name := x.List
		if _, ok := on[name]; !ok {
			name = "?" + name
		}
		on[name] = append(on[name], x.Title)
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(on)) {
		slices.Sort(on[name])
		out = append(out, name+": "+strings.Join(on[name], ", ")+";")
	}
	return strings.Join(out, " ")
}

// moveKillAt: the move kind killed at its nth step, then the starts;
// false where it came to its end first.
func moveKillAt(t *testing.T, seeded, kind, step string, n int) bool {
	t.Helper()
	killed := t.TempDir()
	moveKillCopy(t, seeded, killed)
	at := step + ":" + strconv.Itoa(n)
	out, err := moveKillProcess(killed, kind, at+":kill")
	if !strings.Contains(out, "fault point "+step) {
		if err != nil {
			t.Fatalf("%s not reached, and the move failed: %v\n%s", at, err, out)
		}
		moveKillLook(t, killed, kind, "not killed")
		return false
	}
	for _, again := range []string{"write", "commit"} {
		for m := 1; ; m++ {
			dir := t.TempDir()
			moveKillCopy(t, killed, dir)
			second := again + ":" + strconv.Itoa(m)
			out, err := moveKillProcess(dir, "start", second+":kill")
			reached := strings.Contains(out, "fault point "+again)
			if !reached && err != nil {
				t.Fatalf("killed at %s, the start: %v\n%s", at, err, out)
			}
			if reached {
				if out, err := moveKillProcess(dir, "start", ""); err != nil {
					t.Fatalf("killed at %s and at %s of the start, the next: %v\n%s", at, second, err, out)
				}
				moveKillLook(t, dir, kind, "killed at "+at+", the start at "+second)
				continue
			}
			moveKillLook(t, dir, kind, "killed at "+at)
			break
		}
	}
	return true
}

// moveKillLook: the wiki in dir holds what kind moves in one space alone,
// is clean and has no intent (moveKillTexts); when says after what.
func moveKillLook(t *testing.T, dir, kind, when string) {
	t.Helper()
	in := map[string][]string{}
	for _, space := range []string{"dev", "ops"} {
		for _, b := range moveKillTexts(t, filepath.Join(dir, space)) {
			for _, mark := range moveKillFiles[kind] {
				if strings.Contains(b, mark) {
					in[space] = append(in[space], mark)
				}
			}
		}
		out, err := exec.Command("git", "-C", filepath.Join(dir, space), "status", "--porcelain").Output()
		if err != nil || len(out) > 0 {
			t.Errorf("%s: %s's repository: %q, %v; want it clean", when, space, out, err)
		}
		slices.Sort(in[space])
	}
	want := slices.Sorted(slices.Values(moveKillFiles[kind]))
	if dev, ops := in["dev"], in["ops"]; !(slices.Equal(dev, want) && len(ops) == 0) && !(slices.Equal(ops, want) && len(dev) == 0) {
		t.Errorf("%s: dev holds %q, ops %q; want %q in one of them alone", when, dev, ops, want)
	}
	if es, err := os.ReadDir(filepath.Join(dir, ".zone", "sequences")); len(es) > 0 || err != nil && !os.IsNotExist(err) {
		t.Errorf("%s: intents %v, %v; want none", when, es, err)
	}
}

// moveKillCopy: the wiki in from copied whole into the folder to.
func moveKillCopy(t *testing.T, from, to string) {
	t.Helper()
	if out, err := exec.Command("cp", "-a", from+"/.", to).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// moveKillProcess: this test run again to do do with the wiki in dir,
// with ZONE_FAULT=fault ("": none); its output and error.
func moveKillProcess(dir, do, fault string) (string, error) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestMoveKilledAtEachWriteIsBeforeOrAfterAtTheNextStart$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "MOVE_KILL_DO="+do, "ZONE_DATA="+dir, "ZONE_FAULT="+fault)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// moveKillRun: Zonewiki started on the wiki in ZONE_DATA, then what do
// names: the seed, a move, an edit or deletion of what one moves, a list's
// rename, the space ops reopened and dev's list deleted (settle),
// dev's lists said, or nothing more (start).
func moveKillRun(t *testing.T, do string) {
	wk := NewWiki()
	wk.MakeReady(wk.StartFromSettings(wk.OpenFolder(false)))
	defer wk.Settle()
	alice := access.AsUser("alice")
	if do == "seed" {
		moveKillSeed(t, wk, alice)
		return
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		var err error
		switch do {
		case "list":
			_, asked := wk.Tasks.SetListPlaceOp(ph, alice, "dev/board", "ops", "", "")
			_, err = wk.Tasks.SetListPlaceOp(ph, alice, "dev/board", "ops", digestOf(asked), "")
		case "rename renamed", "rename ahead":
			_, err = wk.Tasks.RenameListOp(ph, alice, "dev/board", strings.TrimPrefix(do, "rename "), "")
		case "edit list":
			for _, x := range wk.Tasks.TaskFiles.Open(alice) {
				if text := moveKillEdits["list"].text; x.Title == text {
					data := jsonobj.Obj{}
					data.Set("title", text+", edited")
					_, err = wk.Tasks.UpdateTask(alice, x.ID, data, "")
				}
			}
		case "edit page", "edit folder":
			at := moveKillEdits[strings.TrimPrefix(do, "edit ")]
			_, _, _, err = wk.Pages.ChangePageOp(ph, alice, at.page, "Edit", "", func(old string) (string, error) {
				return strings.Replace(old, at.text, at.text+", edited", 1), nil
			})
		case "delete page", "delete folder":
			_, err = wk.Pages.DeletePageOp(ph, alice, moveKillEdits[strings.TrimPrefix(do, "delete ")].page, "")
		case "settle":
			asked := wk.Spaces.RestoreSpaceOp(ph, alice, "ops", "")
			if err = wk.Spaces.RestoreSpaceOp(ph, alice, "ops", digestOf(asked)); err == nil {
				_, err = wk.Tasks.DeleteListOp(ph, alice, "dev/board", "", false, "", "")
			}
		case "lists":
			fmt.Printf("dev holds: %s\n", moveKillLists(wk, alice))
		case "page":
			_, _, err = wk.Pages.RenamePageOp(ph, alice, "dev/plan", "ops/plan", "", yesTo(wk, alice, "dev/plan", "ops/plan"))
		case "folder":
			_, _, _, err = wk.Pages.MoveFolderOp(ph, alice, "dev/f", "ops/f", "", folderYes(wk, alice, "dev/f", "ops/f"))
		}
		if err != nil {
			t.Error(err)
		}
	})
}

// moveKillSeed: the spaces dev and ops with what moveKillFiles names in
// dev, and pages in both that link to it.
func moveKillSeed(t *testing.T, wk *Wiki, alice access.Asker) {
	for _, name := range []string{"dev", "ops"} {
		if _, err := wk.Spaces.MakeSpaceOp(alice, name, "", []people.SpaceEntry{}); err != nil {
			t.Fatal(err)
		}
	}
	land := func(rel, text string) {
		if _, err := wk.Store.LandWrites(t.Context(), store.Landing{User: "alice", Message: "Seed " + filepath.Base(rel), Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
			t.Fatal(err)
		}
	}
	land("dev/plan.md", "# Plan\n\nText of the page\n")
	land("dev/f/one.md", "# One\n\nText of the first\n")
	land("dev/f/two.md", "# Two\n\nText of the second, [[one]]\n")
	land("ops/links.md", "# Links\n\n[[/dev/plan]] [[/dev/f/one]]\n")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, alice, "board", false, false, "dev", ""); err != nil {
			t.Fatal(err)
		}
	})
	for _, title := range []string{"Second on the list", "Task on the list"} {
		data := jsonobj.Obj{}
		data.Set("title", title)
		data.Set("list", "dev/board")
		task, err := wk.Tasks.CreateTask(alice, data, "Add a task")
		if err != nil {
			t.Fatal(err)
		}
		if title == "Task on the list" {
			land(fmt.Sprintf("dev/_tasks/files/%s/_assets/a.pdf", task.ID), "bytes of the task's file")
		}
	}
}
