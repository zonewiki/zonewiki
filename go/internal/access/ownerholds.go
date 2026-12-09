// What an owner's task folder holds (OwnerHolds): its lists, its tasks, the
// open ones; and MayPutAt, whether a user may put a list at an owner.

package access

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"

	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
)

// OwnerHeld: what an owner's task folder holds (OwnerHolds): its lists by
// name, and all its tasks, in lists or not, open or closed, and of those
// the open ones and the loose ones: in no list, or in one that is neither
// in its registry nor in lists/ (a list's move cut off between the
// registries).
type OwnerHeld struct {
	Lists              []string
	Tasks, Open, Loose int
}

// Any: whether it holds a list or a task.
func (h OwnerHeld) Any() bool { return len(h.Lists) > 0 || h.Tasks > 0 }

// OneLoose: whether it holds one task in no list and nothing else, which
// listsSaid says as a singular subject ("Its 1 task in no list (…) closes").
func (h OwnerHeld) OneLoose() bool { return len(h.Lists) == 0 && h.Loose == 1 }

// UnreadableTasks: a file or folder of task files, relative to the data
// folder, that can't be read or isn't what Zonewiki writes there, so what
// it holds isn't known.
type UnreadableTasks string

func (u UnreadableTasks) Error() string { return string(u) + " can't be read" }

// OwnerHolds: what owner's task folder holds, read strictly, the one
// answer to "has it lists or tasks": the lists its registry names and
// every list folder it doesn't (by the folder's name), and its tasks.
// What can't be read is UnreadableTasks naming it (a task file by its
// folder, _tasks/), never "nothing" (ReadLists would say none, and a
// removal would then take what it holds along). The owner's folder and
// its task folder and that folder's lists/ that are there but are no
// folder (a link: Zonewiki writes none) are UnreadableTasks too, so no removal follows a link out
// of the wiki (RemovePlaceFolder).
func (ac *Access) OwnerHolds(owner Owner) (OwnerHeld, error) {
	store := ac.TaskFiles
	folder := filepath.ToSlash(store.Folder(owner))
	rel := path.Join(folder, taskfiles.DirName)
	for _, f := range []string{folder, rel, path.Join(rel, taskfiles.ListsDirName)} {
		info, err := os.Lstat(filepath.Join(store.Root(), filepath.FromSlash(f)))
		if folder != "" && err == nil && !info.IsDir() {
			return OwnerHeld{}, UnreadableTasks(f + "/")
		}
	}
	folders, err := listFolders(store.Dir(owner), rel)
	if err != nil {
		return OwnerHeld{}, err
	}
	reg, err := StrictRegistry(store.ListsPath(owner), rel)
	if err != nil {
		return OwnerHeld{}, err
	}
	var held OwnerHeld
	for _, l := range reg.Lists {
		held.Lists = append(held.Lists, l.Name)
	}
	for _, name := range folders {
		if reg.Find(name) == nil {
			held.Lists = append(held.Lists, name)
		}
	}
	open, closed, err := store.OwnerTasksStrict(owner)
	if err != nil {
		return OwnerHeld{}, UnreadableTasks(rel + "/")
	}
	held.Tasks, held.Open = len(open)+len(closed), len(open)
	for _, t := range slices.Concat(open, closed) {
		if !slices.Contains(held.Lists, t.List) {
			held.Loose++
		}
	}
	return held, nil
}

// StrictRegistry: the registry at file (rel: its task folder's path), an
// empty one only where there is no file: one that is a link, can't be
// read, or whose lists aren't a list of entries is UnreadableTasks
// (ParseRegistry, lenient for readers, would drop them).
func StrictRegistry(file, rel string) (*taskfiles.Registry, error) {
	bad := UnreadableTasks(rel + "/" + filepath.Base(file))
	info, err := os.Lstat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return &taskfiles.Registry{}, nil
	case err != nil || !info.Mode().IsRegular():
		return nil, bad
	}
	raw, err := os.ReadFile(file)
	o, ok := jsonobj.Parse(raw)
	if _, isList := jsonobj.As[[]jsonobj.Obj](o["lists"]); err != nil || !ok || o.Has("lists") && !isList {
		return nil, bad
	}
	reg, ok := taskfiles.ParseRegistry(raw)
	if !ok {
		return nil, bad
	}
	return reg, nil
}

// listFolders: the names of the list folders in the task folder dir (rel:
// its path relative to the data folder); none where there is no dir or no
// lists/ in it. UnreadableTasks names a folder that can't be read, or
// anything in lists/ that isn't a folder (a link: Zonewiki writes none).
func listFolders(dir, rel string) ([]string, error) {
	if _, err := os.ReadDir(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, UnreadableTasks(rel + "/")
	}
	entries, err := os.ReadDir(filepath.Join(dir, taskfiles.ListsDirName))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, UnreadableTasks(rel + "/" + taskfiles.ListsDirName + "/")
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			return nil, UnreadableTasks(rel + "/" + taskfiles.ListsDirName + "/" + e.Name())
		}
		names = append(names, e.Name())
	}
	return names, nil
}

// MayPutAt: why user may not put a list or a task into the place of owner
// (a new list, one shared or moved there, a task restored or imported
// there), nil if they may: they see the tasks kept there and write there
// (MayWriteTasksAt). Asked before any name or id is looked at, so who
// isn't in the place is told the same whatever they name, and learns
// nothing of the lists and tasks it has. Who is in an ended space, whose
// lists nobody sees, is told it has ended, and who names a private space
// of theirs that isn't there (removed or never made, told alike) that it
// isn't (MayWriteTasksAt refuses both).
func (ac *Access) MayPutAt(user Asker, owner Owner) error {
	p := ac.OwnerPlace(owner)
	if ac.SeesTasksAt(user, p) || ac.closedTo(p, user) || ac.Own(p, user) && ac.SettingsUnder(user).SpaceGoneIn(p) {
		return ac.MayWriteTasksAt(user, p)
	}
	if g, ok := owner.Group(); ok {
		return refusal.Refuse(MsgListGroupNotMember, g)
	}
	if owner.Shared() {
		return refusal.Refuse(msgNotInMain)
	}
	return refusal.Refuse(MsgNoPrivate)
}
