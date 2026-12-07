package wiki

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"zonewiki/internal/taskfiles"
)

// ownerHeld: what an owner's task folder holds (ownerHolds): its lists by
// name, its open tasks and all its tasks, in lists or not.
type ownerHeld struct {
	lists       []string
	open, tasks int
}

// any: whether it holds a list or a task.
func (h ownerHeld) any() bool { return len(h.lists) > 0 || h.tasks > 0 }

// unreadableTasks: a file or folder of task files, relative to the data
// folder, that can't be read, so what it holds isn't known.
type unreadableTasks string

func (u unreadableTasks) Error() string { return string(u) + " can't be read" }

// ownerHolds: what owner's task folder holds, read strictly, the one
// answer to "has it lists or tasks": the lists its registry names and
// every list folder it doesn't (by the folder's name), and its tasks. A
// registry, folder or task file that can't be read is unreadableTasks,
// never "nothing" (ReadLists would say none, and a removal would then
// take what it holds along).
func (wk *Wiki) ownerHolds(owner Owner) (ownerHeld, error) {
	store := wk.TaskFiles
	rel := path.Join(filepath.ToSlash(store.Folder(owner)), taskfiles.DirName)
	reg, err := store.ReadListsStrict(owner)
	if err != nil {
		return ownerHeld{}, unreadableTasks(path.Join(rel, "lists.json"))
	}
	var held ownerHeld
	for _, l := range reg.Lists {
		held.lists = append(held.lists, l.Name)
	}
	folders, err := listFolders(store.Dir(owner))
	if err != nil {
		return ownerHeld{}, unreadableTasks(rel + "/")
	}
	for _, name := range folders {
		if reg.Find(name) == nil {
			held.lists = append(held.lists, name)
		}
	}
	open, closed, err := store.OwnerTasksStrict(owner)
	if err != nil {
		return ownerHeld{}, unreadableTasks(rel + "/")
	}
	held.open, held.tasks = len(open), len(open)+len(closed)
	return held, nil
}

// listFolders: the names of the list folders in the task folder dir
// (none where there is no dir or no lists/ in it); an error where either
// can't be read.
func listFolders(dir string) ([]string, error) {
	if _, err := os.ReadDir(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(dir, taskfiles.ListsDirName))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}
