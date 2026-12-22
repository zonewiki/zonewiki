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
// is clean and has no intent (the temp files of a write cut off aside,
// which no reader is shown); when says after what.
func moveKillLook(t *testing.T, dir, kind, when string) {
	t.Helper()
	in := map[string][]string{}
	for _, space := range []string{"dev", "ops"} {
		err := filepath.WalkDir(filepath.Join(dir, space), func(path string, e fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case e.IsDir() && e.Name() == ".git":
				return filepath.SkipDir
			case e.IsDir() || atomicfile.IsTemp(e.Name()):
				return nil
			}
			b, err := os.ReadFile(path)
			for _, mark := range moveKillFiles[kind] {
				if strings.Contains(string(b), mark) {
					in[space] = append(in[space], mark)
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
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
// names: the seed, a move, a list's rename, dev's lists said, or nothing
// more (start).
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
