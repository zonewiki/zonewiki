// A task's files where the task goes to another space: a move whose files
// can't go along is refused before anything is written (mayCarryTaskFiles),
// a task restored takes up none of another space (TaskFolderElsewhere), and
// a start leaves alone what an open move names (openSequenceRels).
// What a stopped move left in a folder not the task's space's stays there,
// no one's (KeptFolder). Who reads their past is access/taskfilespast.go's.

package tasks

import (
	"context"
	"fmt"
	"path"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// mayCarryTaskFiles: why the files of the task t can't go with it to the
// list name of owner to (carryTaskFiles), nil when they can or there are
// none to move: in the folder they go to, something that is no folder
// where a folder is needed, or no file where a file goes. Both folders as
// the store lists them (Entries), and an empty folder at a file's place as
// the store's Taken finds it: files it can't list all of, there or here,
// refuse it too, never "none". Asked
// before a write moves the task, so that a refusal leaves it all as it
// was. A task whose id is no folder's name (TaskFilesFolder: stored by
// hand, or a snapshot's) keeps no files: nothing is looked at, and it may
// go (logged).
func (tk *Tasks) mayCarryTaskFiles(t *access.Task, to access.Owner, name string) error {
	from, named := place.TaskFilesFolder(t.Owner, t.ID)
	dest, _ := place.TaskFilesFolder(to, t.ID)
	if !named {
		oplog.Logf("the task %q has an id no folder is named: it keeps no files to go with it", t.ID)
		return nil // nothing is looked at or moved: carryTaskFiles skips it too
	}
	if from == dest {
		return nil
	}
	ctx, files := context.Background(), tk.FileStore()
	var carried []string
	err := files.Entries(ctx, storage.Under(from), func(e storage.Entry) bool {
		carried = append(carried, strings.TrimPrefix(e.Rel, from+"/"))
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
		oplog.Logf("the files of the task %s can't all be looked at: %v", t.ID, err)
		return refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesUnread, name)
	}
	for _, rest := range carried {
		at := dest + "/" + rest
		// A file there goes beside (carriedUpload); an empty folder, which no
		// listing shows, lies there where a disk keeps it (FolderLies).
		kind, listed := there[at]
		if kind == storage.KindLink || folderListed(there, at) || !listed && tk.FolderLies(at) {
			return refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesStay, name, at)
		}
		// Each folder on its way: a file or a link there is no folder.
		f := dest
		for _, part := range strings.Split(rest, "/") {
			if _, ok := there[f]; ok {
				return refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesStay, name, f)
			}
			f += "/" + part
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

// openSequenceRels: every file the open sequences name (OpenSequences)
// in the parts not in place that may be yet, which may be half of a
// change, for CommitLeftTaskFiles to leave alone; an error where they can't be listed
// or one can't be read: never "none open".
func (tk *Tasks) openSequenceRels() (map[string]bool, error) {
	open, err := tk.OpenSequences()
	if err != nil {
		return nil, err
	}
	rels := map[string]bool{}
	for _, o := range open {
		if o.Unreadable {
			return nil, fmt.Errorf("the open sequence %s can't be read", o.ID)
		}
		for _, p := range o.Parts {
			if p.Placed() || p.Left() {
				continue
			}
			for _, rel := range p.Rels {
				rels[rel] = true
			}
		}
	}
	return rels, nil
}

// TaskFolderElsewhere: some space's folder other than owner's holds a
// folder of the task id's files: a deleted task's of another space, a
// dialog's not saved, which a task restored or imported under that id into
// owner's space must not take up (it is skipped, as a task whose id is
// there). Owner's own folder never does; anything the store lists in it
// does, and so does a folder it can't list all of. An id that is no
// folder's name (TaskFilesFolder; a snapshot's "_note1") takes up none:
// nothing is looked at, and its task is put back without files.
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
