// The names of the spaces' lists, for what a commit message names only to
// who sees that space's tasks (namesListUnseen, access.go): read from the
// task store's registries and kept while the spaces' folders and their
// files look the same.

package access

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasksyntax"
)

// spaceListNames: the names of every space's lists, and whose (each
// space's owner in the task store that has a list of that name, as a name
// is one list's in its space only): what a commit message names only to
// who sees that space's tasks (HideNames). The main space's lists
// (SharedOwner), and every made space's with a folder (madeSpacesOnDisk),
// whether or not it has a file and whatever the groups are called: a list
// is the space's, whoever its members are.
// Kept as read (spaceLists) for as long as the spaces' folders are the
// same ones and the look at the files it was read from is the same
// (spaceListsLook): spaces/ is listed, but no registry read again while
// nothing changed. The folders are listed, not told by spaces/'s time: a
// folder made within one tick of the file system's clock, or while the
// names were read, would otherwise be missed for good. ok false when
// spaces/ can't be listed or a registry there can't be read (ReadListsStrict;
// one that isn't there has no lists): their names aren't known, and nothing
// is kept.
func (ac *Access) spaceListNames() (names map[string][]Owner, ok bool) {
	spaces, err := ac.madeSpacesOnDisk()
	if err != nil {
		return nil, false
	}
	look, sure := ac.spaceListsLook(spaces)
	if b := ac.SpaceLists.Load(); sure && b != nil && slices.Equal(b.Spaces, spaces) && b.Look == look {
		return b.Names, true
	}
	b := &tasksyntax.SpaceListBook{Spaces: spaces, Look: look, Names: map[string][]Owner{}}
	for _, owner := range tasksyntax.SpaceListOwners(spaces) {
		r, err := ac.TaskFiles.ReadListsStrict(owner)
		if err != nil {
			return nil, false
		}
		for _, l := range r.Lists {
			b.Names[l.Name] = append(b.Names[l.Name], owner)
		}
	}
	if sure {
		ac.SpaceLists.Store(b)
	}
	return b.Names, true
}

// spaceListsLook: a word that is another one when the spaces' lists may
// have changed: spaces/ itself, the main space's registry and each of
// spaces' by its time and size (a change by hand too), and the task
// store's count of its own writes to them (Word: two within one tick of
// the file system's clock). A look at each file, not a read. sure false
// where a registry couldn't be looked at (an error but "not there"): the
// word then says nothing, and what is read by it is not kept, so the
// next look reads again rather than keeping names a blank stood for.
func (ac *Access) spaceListsLook(spaces []string) (word string, sure bool) {
	var b strings.Builder
	sure = true
	add := func(st os.FileInfo) {
		if st != nil {
			b.WriteString(strconv.FormatInt(st.ModTime().UnixNano(), 36) + ":" + strconv.FormatInt(st.Size(), 36))
		}
		b.WriteByte(' ')
	}
	add(ac.spacesFolderStat())
	var places []taskfiles.Place
	for _, owner := range tasksyntax.SpaceListOwners(spaces) {
		st, err := os.Stat(ac.TaskFiles.ListsPath(owner))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			sure = false
		}
		add(st)
		places = append(places, taskfiles.Place{Owner: owner})
	}
	return b.String() + ac.TaskFiles.Word(taskfiles.Everyone, places), sure
}
