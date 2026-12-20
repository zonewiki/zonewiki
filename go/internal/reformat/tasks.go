// The format's rewrite of tasks' texts, of the lists' registries and of
// lists' addresses in any text (design-6c section 3, 6c2b). A list's
// address names its space by its name, not its folder (main/todo,
// dev/todo, private/journal/todo; tasksyntax.ParseListAddress), so the
// new layout reads each as the old did: only a space the run renames
// changes it. Embeds of pages and lists need nothing more: no page
// changes space in the format, so a [[tasks: list=todo]] keeps the lists
// of the space it is in (the move rewrite embeds.Kinds.Rewrite makes
// would be none), and a [[task:…]] names a task's id, which doesn't move.

package reformat

import (
	"strings"

	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// TaskText: the text of a task of owner (its title, notes or a comment)
// as the new layout needs it, its links rewritten as Text rewrites a
// page's, read from its owner's space's top under each layout
// (place.FromOwner): under the old one the wiki's top, under the new one
// the top of its space, renamed as the run says. There is no page, so a
// link to an upload of its own space is written by its address too. A
// task of an owner whose space the plan doesn't keep (an orphan's, or
// one with no space) is as it is.
func TaskText(pl *Plan, owner taskmodel.Owner, text string) (string, TextReport) {
	newOwner := pl.newOwner(owner)
	key, ok := place.OwnerSpace(newOwner)
	if !ok || !pl.keeps(key) {
		return text, TextReport{}
	}
	from, to := place.FromOwner(place.OneStore, owner), place.FromOwner(place.SpaceStores, newOwner)
	r := linkRewrite{pl: pl, from: from, to: to, convert: place.Convert(from, to, pl.Moved), newKey: key}
	user, _ := owner.User()
	return r.all(text, textHome(user))
}

// Registry: the registry of the lists of owner (its _tasks' file of
// lists) with its pins and the keys of its own tabs of lists (list_tabs)
// that name a list of a space the run renames renamed, through the
// rename path of a list's rename (tasksyntax.RenameRefs); renamed, how
// many were (the registry is to be written where any was); left, the
// addresses kept that no longer name for each reader what they named
// (listRename). where: its file, for the log.
func Registry(pl *Plan, owner taskmodel.Owner, reg *taskfiles.Registry, where string) (renamed int, left []string) {
	user, _ := owner.User()
	renamed = tasksyntax.RenameRefs(reg, pl.listRename(textHome(user), func(ref string) { left = append(left, ref) }), where)
	return renamed, left
}

// TasksFile: the old head's file at oldRel (slash-separated, as Text's)
// with raw its bytes as the new layout needs it, where it is a task file
// (taskfiles' FileOwner) or a registry (ListsOwner) of an owner under the
// old layout: each task's title, notes and comments through TaskText, a
// registry through Registry, written anew only where one changed; raw as
// it is where nothing did or it can't be read as one (the old wiki reads
// it so too). rep: the links rewritten (a registry's pins and keys
// renamed), and those left as written, a registry's kept addresses too;
// raw as it is for any other file.
func TasksFile(pl *Plan, oldRel string, raw []byte) (out []byte, rep TextReport, err error) {
	st := &taskfiles.Store{FolderOwner: oneStoreTaskFolderOwner}
	if owner, isReg := st.ListsOwner(oldRel); isReg {
		reg, parsed := taskfiles.ParseRegistry(raw)
		if !parsed {
			return raw, rep, nil
		}
		renamed, left := Registry(pl, owner, reg, oldRel)
		if rep.Rewritten, rep.Left = renamed, left; renamed > 0 {
			raw = []byte(reg.Encode())
		}
		return raw, rep, nil
	}
	owner, isTasks := st.FileOwner(oldRel)
	if !isTasks {
		return raw, rep, nil
	}
	tasks, parsed := taskmodel.Parse(raw)
	if !parsed {
		return raw, rep, nil
	}
	changed := false
	text := func(s *string) {
		t, r := TaskText(pl, owner, *s)
		changed = changed || t != *s
		*s, rep.Rewritten, rep.Left = t, rep.Rewritten+r.Rewritten, append(rep.Left, r.Left...)
	}
	for _, t := range tasks {
		text(&t.Title)
		text(&t.Description)
		for i := range t.Comments {
			text(&t.Comments[i].Text)
		}
	}
	if !changed {
		return raw, rep, nil
	}
	enc, err := taskmodel.Encode(tasks)
	return []byte(enc), rep, err
}

// IsTasksFile: the old head's file at oldRel is one TasksFile rewrites: a
// task file or a registry of an owner under the old layout.
func IsTasksFile(oldRel string) bool { return taskfiles.TaskRel(oldRel, oneStoreTaskFolderOwner) }

// oneStoreTaskFolderOwner: whose task files a folder holds under the old
// layout, as the task store read it there (access's taskFolderOwner):
// the top's the shared owner's, any other place.OneStore's FolderOwner.
func oneStoreTaskFolderOwner(folder string) (taskmodel.Owner, bool) {
	if folder == place.OneStore.OwnerFolder(taskmodel.SharedOwner()) {
		return taskmodel.SharedOwner(), true
	}
	return place.OneStore.FolderOwner(folder)
}

// textHome: whose a text's private/ addresses are: the user whose
// personal or private space it is in, who alone reads it there; "" for
// any other space's text, where private/ names each reader's own.
type textHome string

// textHome: the textHome of the page at the old rel.
func (pl *Plan) textHome(oldRel string) textHome {
	o, _ := access.OneStorePlaceOf(pl.settings, oldRel).TasksOwner()
	user, _ := o.User()
	return textHome(user)
}

// listsRenamed: text with the addresses of lists its [[tasks: list=…]]
// embeds and its /tasks?list= links name renamed where they name a space
// the run renames (listRename; tasksyntax.RenameListInText, the path a
// list's rename takes), the rest and code as written; each kept that
// listRename gives left handed to it.
func (pl *Plan) listsRenamed(text string, home textHome, left func(ref string)) string {
	if len(pl.renames) == 0 {
		return text
	}
	rename := pl.listRename(home, left)
	return tasksyntax.RenameListInText(text, taskmodel.SharedOwner(), func(ref string, _ taskmodel.Owner) string { return rename(ref) })
}

// listRename: a list's address as written after the run's renames, read
// in a text of home: <space>/<name> of a renamed made space with its new
// name, private/<space>/<name> of home's private space renamed so; any
// other as it is (a plain name: its space's list, whatever its name;
// main/, private/ of a reader not known). A private/<space>/ address read
// where private/ is each reader's own (home ""), of a space some user's
// private space of that name is that the run renames, is kept and given
// to left: it can't be written for each reader, and after the run it
// shows nothing to that user.
func (pl *Plan) listRename(home textHome, left func(ref string)) func(ref string) string {
	return func(ref string) string {
		a := tasksyntax.ParseListAddress(ref)
		space, private := strings.CutPrefix(a.Space, tasksyntax.AddressPrivate+"/")
		to := ""
		switch {
		case private && home == "" && pl.privateRenamed(space):
			left(ref)
		case private && home != "":
			if s, ok := pl.newOwner(taskmodel.PrivateSpaceOwner(string(home), space)).Space(); ok && s != space {
				to = tasksyntax.AddressPrivate + "/" + s
			}
		case !private && a.Space != tasksyntax.AddressPrivate && a.Space != tasksyntax.AddressMain && a.Space != "":
			if g, ok := pl.newOwner(taskmodel.SpaceOwner(a.Space)).Group(); ok && g != a.Space {
				to = g
			}
		}
		if to == "" {
			return ref
		}
		return tasksyntax.ListAddress{Space: to, Name: a.Name}.String()
	}
}

// privateRenamed: some user's private space named space is one the run
// renames.
func (pl *Plan) privateRenamed(space string) bool {
	for _, sp := range pl.Spaces {
		if o, ok := sp.Place.TasksOwner(); ok && sp.Renamed {
			if s, ok := o.Space(); ok && s == space {
				return true
			}
		}
	}
	return false
}

// newOwner: the owner o of the old layout as the run renames its space:
// a renamed made space's group, a user's renamed private space; else o.
func (pl *Plan) newOwner(o taskmodel.Owner) taskmodel.Owner {
	for _, sp := range pl.Spaces {
		if old, ok := sp.Place.TasksOwner(); ok && sp.Renamed && old == o {
			renamed, _ := pl.renamed(sp.Place).TasksOwner()
			return renamed
		}
	}
	return o
}

// keeps: key is the key of a space of the plan's table.
func (pl *Plan) keeps(key string) bool {
	for _, sp := range pl.Spaces {
		if sp.Key == key {
			return true
		}
	}
	return false
}
