package taskfiles

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/taskmodel"
)

// ownerHoldsPut writes text to rel in f's wiki, past the task store (by
// hand: fixture.put).
func ownerHoldsPut(t *testing.T, f *fixture, rel, text string) {
	t.Helper()
	f.put(t, rel, text)
}

const ownerHoldsTask = `[{"id":"t1","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`

// What a space's task folder holds is said by a strict read: a list folder
// the registry doesn't name is a list (by its folder's name), a task in no
// list is counted, and a registry that can't be read is an error, never
// "nothing".
func TestOwnerHoldsReadsTheFilesStrictly(t *testing.T) {
	t.Parallel()
	f := newStore(t)
	garden := taskmodel.SpaceOwner("garden")
	if held, err := f.OwnerHolds(garden); err != nil || held.Any() {
		t.Fatalf("an empty space holds %+v, %v", held, err)
	}
	ownerHoldsPut(t, f, "spaces/garden/_tasks/lists/x/tasks.json", strings.Replace(ownerHoldsTask, `"title"`, `"list":"x","title"`, 1))
	ownerHoldsPut(t, f, "spaces/garden/_tasks/tasks.json", strings.Replace(ownerHoldsTask, "t1", "t2", 1))
	held, err := f.OwnerHolds(garden)
	if err != nil || !slices.Equal(held.Lists, []string{"x"}) || held.Tasks != 2 || held.Loose != 1 || held.OneLoose() {
		t.Errorf("a list folder with no entry: %+v, %v", held, err)
	}
	ownerHoldsPut(t, f, "spaces/garden/_tasks/lists.json", "{not json")
	if _, err := f.OwnerHolds(garden); err == nil {
		t.Error("an unreadable registry read as an answer")
	}
}

// Whatever in the task folder can't be read, or isn't what Zonewiki
// writes there, is an error naming it (relative to the data folder), not
// "nothing": a registry that is a link leading nowhere or of the wrong
// shape, a link among the list folders or the tasks, a file where a
// folder goes, the space's folder or its task folder a link (the store
// reads through none, and no removal follows one), a folder or file it may
// not read; on a store with no disk, the registry it can't read alone.
func TestOwnerHoldsNamesWhatItCantRead(t *testing.T) {
	t.Parallel()
	const dir = "spaces/garden/_tasks"
	link := func(target, at string) func(t *testing.T, f *fixture) {
		return func(t *testing.T, f *fixture) {
			p := filepath.Join(f.root, at)
			os.RemoveAll(p)
			ownerHoldsDo(t, os.MkdirAll(filepath.Dir(p), 0o755))
			ownerHoldsDo(t, os.Symlink(target, p))
		}
	}
	for _, c := range []struct {
		name, want string
		put        func(t *testing.T, f *fixture)
	}{
		{"dangling registry", dir + "/lists.json", link("/nowhere", dir+"/lists.json")},
		{"registry's shape", dir + "/lists.json", func(t *testing.T, f *fixture) { f.put(t, dir+"/lists.json", `{"lists": 5}`) }},
		{"linked list folder", dir + "/lists/x", link(t.TempDir(), dir+"/lists/x")},
		{"linked task file", dir + "/tasks.json", link(filepath.Join(t.TempDir(), "tasks.json"), dir+"/tasks.json")},
		{"a link in a list's folder", dir + "/lists/x", link("/nowhere", dir+"/lists/x/tasks.json")},
		{"a file in lists/", dir + "/lists/x", func(t *testing.T, f *fixture) {
			ownerHoldsDo(t, os.MkdirAll(filepath.Join(f.root, dir, "lists"), 0o755))
			ownerHoldsDo(t, os.WriteFile(filepath.Join(f.root, dir, "lists/x"), nil, 0o644))
		}},
		{"lists/ a file", dir + "/lists/", func(t *testing.T, f *fixture) {
			ownerHoldsDo(t, os.WriteFile(filepath.Join(f.root, dir, "lists"), nil, 0o644))
		}},
		{"the task folder a file", dir + "/", func(t *testing.T, f *fixture) {
			os.RemoveAll(filepath.Join(f.root, dir))
			ownerHoldsDo(t, os.WriteFile(filepath.Join(f.root, dir), nil, 0o644))
		}},
		{"linked task folder", dir + "/", link(t.TempDir(), dir)},
		{"linked space folder", "spaces/garden/", link(t.TempDir(), "spaces/garden")},
		{"lists folder", dir + "/lists/", func(t *testing.T, f *fixture) {
			ownerHoldsDo(t, os.MkdirAll(filepath.Join(f.root, dir, "lists/x"), 0o755))
			ownerHoldsDo(t, os.Chmod(filepath.Join(f.root, dir, "lists"), 0))
		}},
		{"registry", dir + "/lists.json", func(t *testing.T, f *fixture) {
			f.put(t, dir+"/lists.json", `{"lists":[]}`)
			TasksFilesUnreadable(t, f.lander, f.root, dir+"/lists.json")
		}},
		{"task folder", dir + "/", func(t *testing.T, f *fixture) {
			ownerHoldsDo(t, os.Chmod(filepath.Join(f.root, dir), 0))
		}},
	} {
		if !TasksFilesOnDisk && c.name != "registry's shape" && c.name != "registry" {
			continue // links, modes and a file where a folder goes: only a disk holds them
		}
		if (c.name == "lists folder" || c.name == "task folder" || c.name == "registry") && TasksFilesOnDisk && !modetest.FolderModeHolds(t) {
			continue // root reading past the mode: run with DAC_OVERRIDE and DAC_READ_SEARCH dropped
		}
		f := newStore(t)
		ownerHoldsDo(t, os.MkdirAll(filepath.Join(f.root, dir), 0o755))
		c.put(t, f)
		want := c.want
		if c.name == "registry" && !TasksFilesOnDisk {
			want = dir + "/" // its broken entry fails the folder's listing, the folder named
		}
		_, err := f.OwnerHolds(taskmodel.SpaceOwner("garden"))
		if err == nil || !strings.HasPrefix(err.Error(), want+" ") {
			t.Errorf("%s: %v", c.name, err)
		}
		os.Chmod(filepath.Join(f.root, dir), 0o755)
		os.Chmod(filepath.Join(f.root, dir, "lists"), 0o755)
	}
}

func ownerHoldsDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A registry's stamp is the store's look at it: none where there is no
// file, another one for a file put in its place at the same size, and an
// error, never "none", where the way to it is a link. StrictRegistry reads
// the same file: empty where there is none, its lists where there is one.
func TestARegistrysStampIsTheStoresLook(t *testing.T) {
	t.Parallel()
	f := newStore(t)
	garden := taskmodel.SpaceOwner("garden")
	if stamp, err := f.RegistryStamp(garden); stamp != "" || err != nil {
		t.Errorf("no registry: %q, %v", stamp, err)
	}
	if reg, err := f.StrictRegistry(garden); err != nil || len(reg.Lists) != 0 {
		t.Errorf("no registry read as %+v, %v", reg, err)
	}
	ownerHoldsPut(t, f, "spaces/garden/_tasks/lists.json", `{"lists":[{"name":"beds"}]}`)
	first, err := f.RegistryStamp(garden)
	if first == "" || err != nil {
		t.Fatalf("a registry: %q, %v", first, err)
	}
	if reg, err := f.StrictRegistry(garden); err != nil || len(reg.Lists) != 1 || reg.Lists[0].Name != "beds" {
		t.Errorf("the registry read as %+v, %v", reg, err)
	}
	if TasksFilesOnDisk {
		ownerHoldsPut(t, f, "spaces/garden/_tasks/lists.json.new", `{"lists":[{"name":"weed"}]}`)
		ownerHoldsDo(t, os.Rename(filepath.Join(f.root, "spaces/garden/_tasks/lists.json.new"), filepath.Join(f.root, "spaces/garden/_tasks/lists.json")))
	} else {
		ownerHoldsPut(t, f, "spaces/garden/_tasks/lists.json", `{"lists":[{"name":"weed"}]}`)
	}
	if again, err := f.RegistryStamp(garden); again == first || err != nil {
		t.Errorf("a registry put in its place: %q, %v", again, err)
	}
	if !TasksFilesOnDisk {
		return // a link on the way: only a disk holds one
	}
	away := t.TempDir()
	ownerHoldsDo(t, os.Rename(filepath.Join(f.root, "spaces/garden"), filepath.Join(away, "garden")))
	ownerHoldsDo(t, os.Symlink(filepath.Join(away, "garden"), filepath.Join(f.root, "spaces/garden")))
	if stamp, err := f.RegistryStamp(garden); err == nil {
		t.Errorf("a registry through a link: %q", stamp)
	}
}
