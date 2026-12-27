// A task's files where the task goes to another space: a move whose files
// can't go along is refused before anything is written (mayCarryTaskFiles),
// and a task imported takes up none of another space (TaskFolderElsewhere).
// What a stopped move left in a folder not the task's space's stays there,
// no one's (KeptFolder). Who reads their past is access/taskfilespast.go's.

package tasks

import (
	"context"
	"path"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasksyntax"
)

// mayCarryTaskFiles: why the files of the task id can't go with it from
// the folder of owner from to the list name of owner to ("": the Inbox;
// carryTaskFiles), nil when they can or there are none to move: in the
// folder they go to, something that is no folder where a folder is needed,
// or no file where a file goes. The refusal names the task's folder there,
// never a file, whose name is content (sharing mode). Both folders as the store lists them
// (Entries), and an empty folder at a file's place as the store's Taken
// finds it: files it can't list all of, there or here, refuse it too,
// never "none". Asked before a write moves the task, so that a refusal
// leaves it all as it was. A task whose id is no folder's name (TaskFilesFolder: stored by
// hand, or a snapshot's) keeps no files: nothing is looked at, and it may
// go (logged).
func (tk *Tasks) mayCarryTaskFiles(id string, from, to access.Owner, name string) error {
	src, named := place.TaskFilesFolder(from, id)
	dest, _ := place.TaskFilesFolder(to, id)
	if !named {
		oplog.Logf("the task %q has an id no folder is named: it keeps no files to go with it", id)
		return nil // nothing is looked at or moved: carryTaskFiles skips it too
	}
	if src == dest {
		return nil
	}
	if name == "" {
		name = tasksyntax.InboxRef
	}
	ctx, files := context.Background(), tk.FileStore()
	var carried []string
	err := files.Entries(ctx, storage.Under(src), func(e storage.Entry) bool {
		carried = append(carried, strings.TrimPrefix(e.Rel, src+"/"))
		return true
	})
	there := map[string]storage.Kind{}
	if err == nil && len(carried) > 0 {
		err = files.Entries(ctx, storage.Under(dest).And(storage.In(path.Dir(dest))), func(e storage.Entry) bool {
			there[e.Rel] = e.Kind
			return true
		})
	}
	if err != nil {
		oplog.Logf("the files of the task %s can't all be looked at: %v", id, err)
		return refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesUnread, name)
	}
	for _, rest := range carried {
		at := dest + "/" + rest
		// A file there goes beside (carriedUpload); an empty folder, which no
		// listing shows, lies there where a disk keeps it (FolderLies).
		kind, listed := there[at]
		if kind == storage.KindLink || folderListed(there, at) || !listed && tk.FolderLies(at) {
			return refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesStay, name, dest)
		}
		// Each folder on its way: a file or a link there is no folder.
		f := dest
		for _, part := range strings.Split(rest, "/") {
			if _, ok := there[f]; ok {
				return refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesStay, name, dest)
			}
			f += "/" + part
		}
	}
	return nil
}

// mayFileTaskFiles: mayCarryTaskFiles of the task t as a write files it in
// a list: from its owner's folder, or, a new one (fresh), from where its
// dialog's files wait, if there are any (UnsavedOwner, as the landing asks
// it).
func (tk *Tasks) mayFileTaskFiles(t *access.Task, fresh bool, to access.Owner, name string) error {
	from := t.Owner
	if fresh {
		var waits bool
		if from, waits = tk.UnsavedOwner(t.ID); !waits {
			return nil
		}
	}
	return tk.mayCarryTaskFiles(t.ID, from, to, name)
}

// mayCarryListFiles: why the files of the list l's tasks (of tasks) can't
// go with them to the list name of owner to: the first such task's
// (mayCarryTaskFiles). Asked before the list's question, unlike one task's:
// who asks it writes there already, and a dialog that says its refusal
// again without a yes (CheckListPlace) would only put the question again.
func (tk *Tasks) mayCarryListFiles(l tasksyntax.ListInfo, tasks []*access.Task, to access.Owner, name string) error {
	if to == l.Owner {
		return nil // within a space nothing moves
	}
	for _, t := range tasks {
		if t.List != l.Name || t.Owner != l.Owner {
			continue
		}
		if err := tk.mayCarryTaskFiles(t.ID, t.Owner, to, name); err != nil {
			return err
		}
	}
	return nil
}

// folderListed: the listing there holds something below at, so at is a
// folder, where a carried file can't go (mayCarryTaskFiles).
func folderListed(there map[string]storage.Kind, at string) bool {
	for rel := range there {
		if strings.HasPrefix(rel, at+"/") {
			return true
		}
	}
	return false
}

// TaskFolderElsewhere: some space's folder other than owner's holds a
// folder of the task id's files: a deleted task's of another space, a
// dialog's not saved, which a task imported under that id into
// owner's space must not take up (it is skipped, as a task whose id is
// there). Owner's own folder never does; anything the store lists in it
// does, and so does a folder it can't list all of. An id that is no
// folder's name ("_note1", TaskFilesFolder) takes up none: nothing is
// looked at.
func (tk *Tasks) TaskFolderElsewhere(id string, owner access.Owner) bool {
	mine, named := place.TaskFilesFolder(owner, id)
	if !named {
		return false // no folder is its: it takes none up (and KeptFolder gives it no files)
	}
	folders, err := tk.TaskFilesFolders()
	if err != nil {
		return true // which folders hold it can't be told
	}
	for _, folder := range folders {
		here := folder + "/" + id
		if here == mine {
			continue
		}
		held := false
		err := tk.FileStore().Entries(context.Background(), storage.Under(here), func(storage.Entry) bool {
			held = true
			return false
		})
		if held || err != nil {
			return true
		}
	}
	return false
}
