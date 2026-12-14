// What an owner's task folder holds (OwnerHolds): its lists, its tasks, the
// open ones, read strictly through the store, so that a place's removal or
// move never goes ahead on what couldn't be read.

package taskfiles

import (
	"context"
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"zonewiki/internal/jsonobj"
	"zonewiki/internal/storage"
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

// Unreadable: a file or folder of task files, relative to Root, that can't
// be read or isn't what Zonewiki writes there, so what it holds isn't
// known (a folder's name ends in "/").
type Unreadable string

func (u Unreadable) Error() string { return string(u) + " can't be read" }

// OwnerHolds: what owner's task folder holds, read strictly through the
// store, the one answer to "has it lists or tasks": the lists its
// registry names and every list folder it doesn't (by the folder's name),
// and its tasks. What can't be read is Unreadable naming it (a task file
// by its folder, _tasks/), never "nothing" (ReadLists would say none, and
// a removal would then take what it holds along); so is a link on the way
// to the task folder or in it, and a file where a folder goes: the store
// reads through none, and no removal follows a link out of the wiki.
func (s *Store) OwnerHolds(owner Owner) (OwnerHeld, error) {
	rel, err := s.relOf(s.Dir(owner))
	if err != nil {
		return OwnerHeld{}, Unreadable(filepath.ToSlash(s.Folder(owner)) + "/")
	}
	folder := filepath.ToSlash(s.Folder(owner))
	if folder != "" {
		if _, err := s.Storage().List(context.Background(), folder); err != nil {
			return OwnerHeld{}, Unreadable(folder + "/") // a link to the place's folder, or on the way
		}
	}
	folders, err := s.listFolders(folder, rel)
	if err != nil {
		return OwnerHeld{}, err
	}
	reg, err := s.StrictRegistry(owner)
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
	open, closed, err := s.OwnerTasksStrict(owner)
	if err != nil {
		return OwnerHeld{}, Unreadable(rel + "/")
	}
	held.Tasks, held.Open = len(open)+len(closed), len(open)
	for _, t := range slices.Concat(open, closed) {
		if !slices.Contains(held.Lists, t.List) {
			held.Loose++
		}
	}
	return held, nil
}

// StrictRegistry: owner's registry, an empty one only where there is no
// file: one that is a link or on a way through one, can't be read, or
// whose lists aren't a list of entries is Unreadable (ParseRegistry,
// lenient for readers, would drop them; ReadListsStrict takes such lists
// as none).
func (s *Store) StrictRegistry(owner Owner) (*Registry, error) {
	rel, err := s.relOf(s.ListsPath(owner))
	if err != nil {
		return nil, Unreadable(path.Join(filepath.ToSlash(s.Folder(owner)), DirName, ListsName))
	}
	bad := Unreadable(rel)
	raw, err := s.readRegistry(owner)
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return &Registry{}, nil
	case err != nil:
		return nil, bad
	}
	o, ok := jsonobj.Parse(raw)
	if _, isList := jsonobj.As[[]jsonobj.Obj](o["lists"]); !ok || o.Has("lists") && !isList {
		return nil, bad
	}
	reg, ok := ParseRegistry(raw)
	if !ok {
		return nil, bad
	}
	return reg, nil
}

// listFolders: the names of the list folders in the task folder rel of
// the owner's folder (both relative to Root), A–Z, by one walk of the
// store's Entries: a list's folder is one that holds something (as git
// keeps folders). Unreadable names a folder the walk couldn't go into,
// and anything in lists/ that isn't a folder, the task folder or lists/
// that is a file, and a link there or in a list's folder (Zonewiki writes
// none).
func (s *Store) listFolders(folder, rel string) ([]string, error) {
	lists := rel + "/" + ListsDirName
	in := storage.In(rel).And(storage.Under(lists))
	if folder != "" {
		in = in.And(storage.In(folder))
	}
	var names []string
	var bad error
	err := s.Storage().Entries(context.Background(), in, func(e storage.Entry) bool {
		inside, inLists := strings.CutPrefix(e.Rel, lists+"/")
		name, below, _ := strings.Cut(inside, "/")
		switch {
		case e.Rel == rel || e.Rel == lists:
			bad = Unreadable(e.Rel + "/")
		case !inLists:
			if path.Dir(e.Rel) == rel && e.Kind == storage.KindLink {
				bad = Unreadable(e.Rel)
			}
		case below == "" || e.Kind == storage.KindLink:
			bad = Unreadable(lists + "/" + name)
		case !slices.Contains(names, name):
			names = append(names, name)
		}
		return bad == nil
	})
	switch {
	case bad != nil:
		return nil, bad
	case err != nil:
		return nil, listedUnreadable(err, rel)
	}
	slices.Sort(names)
	return names, nil
}

// listedUnreadable: the Unreadable of a listing of the task folder rel
// that failed with err: the first folder it couldn't go into, else the
// first entry it couldn't read (a store without folders), else rel.
func listedUnreadable(err error, rel string) error {
	var skipped *storage.Skipped
	switch {
	case errors.As(err, &skipped) && len(skipped.Folders) > 0:
		return Unreadable(skipped.Folders[0] + "/")
	case errors.As(err, &skipped) && len(skipped.Files) > 0:
		return Unreadable(skipped.Files[0])
	}
	return Unreadable(rel + "/")
}
