// Page operations, renames: a page, a folder of pages, a tag in pages and
// tasks. The door every write goes through is pageops.go.

package content

import (
	"context"
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// CheckRename: why user can't rename slug to newSlug, if not; else the
// files of both. The MCP tool asks it before it asks for the guides. yes:
// the digest of the question of a move to another space the door put and
// was told yes to, "" for none (checkReaders).
func (cn *Content) CheckRename(user access.Asker, slug, newSlug, yes string) (path, newPath string, err error) {
	slug, newSlug = entryName(slug), entryName(newSlug)
	if path, err = cn.WritablePage(user, slug); err != nil {
		return "", "", err
	}
	switch newPath = cn.PagePathKey(newSlug); {
	case cn.IsProtected(slug):
		err = refusal.RefuseAs(refusal.RefusedProtected, msgPageHomeNotRenamed, slug)
	case newSlug == slug:
		err = refusal.RefuseAs(refusal.RefusedUnchanged, msgPageAlreadyCalled, slug)
	default:
		err = cn.checkTarget(user, slug, newSlug, yes)
	}
	return path, newPath, err
}

// checkTarget: why the page slug, which user may write (the door asked),
// can't move to newSlug, a new name for it, if not: a folder Zonewiki
// skips, a place user doesn't write in (another user's personal space, a
// made space they aren't in, which says nothing of whether there is such a
// space, a guide's name not theirs to write), a page there already, or a
// move to another space the door hasn't asked about yet (checkReaders: an
// AskError then).
func (cn *Content) checkTarget(user access.Asker, slug, newSlug, yes string) error {
	switch {
	case !cn.PageNamed(newSlug):
		return cn.unsafeRefusal(user, newSlug)
	case cn.ReadOnly(user, newSlug):
		return refusal.RefuseSaid(refusal.RefusedReadOnly, cn.ReadOnlyWhy(user, newSlug))
	case !cn.CanWrite(user, newSlug):
		return refusal.Refuse(msgPageFolderNotYours, newSlug, cn.NotYoursFolder(newSlug))
	}
	if err := cn.pageTaken(newSlug); err != nil {
		return err
	}
	if err := cn.MovePullsRefused(user, map[string]string{slug: newSlug}); err != nil {
		return err
	}
	if err := cn.UploadsRefused(map[string]string{slug: newSlug}); err != nil {
		return err
	}
	return cn.checkReaders(map[string]string{slug: newSlug}, yes)
}

// RenamePageOp renames the page, links to it following (movePage); what
// it held uncommitted is committed first, once the rename may be made, so
// the rename's commit only moves it and a refused one commits nothing. changed: the files whose links were re-pointed, of those user
// sees (the links on everyone's pages follow, but what user is told of
// counts nothing they may not see).
func (cn *Content) RenamePageOp(user access.Asker, slug, newSlug, suffix, yes string) (changed []string, kept bool, err error) {
	slug, newSlug = entryName(slug), entryName(newSlug)
	path, newPath, err := cn.CheckRename(user, slug, newSlug, yes)
	if err != nil {
		return nil, false, err
	}
	keep := func() (err error) {
		kept, err = cn.KeepPending(path, slug)
		return err
	}
	changed, err = cn.movePage(user, path, newPath, slug, newSlug, commitwords.PageRenamed.Say(slug, newSlug)+suffix, keep)
	return cn.SeenFiles(user, changed), kept, err
}

// CheckFolderMove: why user can't move folder to newFolder, if not; else
// the files of the pages in it. A space's own folder or one above it
// (SpaceTop) isn't moved: Move folder… doesn't offer it, and rename_page
// is refused it here (folderTopRefused). Then CheckFolderPages.
func (cn *Content) CheckFolderMove(user access.Asker, folder, newFolder, yes string) ([]string, error) {
	folder, newFolder = entryName(folder), entryName(newFolder)
	if cn.SpaceTop(user, folder) {
		return nil, cn.folderTopRefused(user, folder)
	}
	return cn.CheckFolderPages(user, folder, newFolder, yes)
}

// folderTopRefused: why the folder, a space's own or one above it
// (SpaceTop), isn't moved: user's own private space's says what moves it.
func (cn *Content) folderTopRefused(user access.Asker, folder string) error {
	if !access.SpaceTopByName(folder) {
		return refusal.Refuse(msgFolderPrivateTop, folder)
	}
	return refusal.Refuse(msgFolderSpaceTop, folder)
}

// CheckFolderPages: CheckFolderMove of a folder that isn't a space's own:
// why not, if not; else the files of the pages. Each page is asked where
// it is and where it lands (CanWrite of both; one of a place they see but don't write, a space
// they read alone, refused as that place says: ReadOnlyWhy); a move to
// another space is asked once for them all (checkReaders, yes as for
// CheckRename). The pages are listed whole or not moved: a listing that
// skipped an entry it couldn't read refuses the move (the page would be
// left behind), and so does a target the store couldn't say is free.
func (cn *Content) CheckFolderPages(user access.Asker, folder, newFolder, yes string) ([]string, error) {
	folder, newFolder = entryName(folder), entryName(newFolder)
	switch {
	case newFolder == folder:
		return nil, refusal.RefuseAs(refusal.RefusedUnchanged, msgFolderAlreadyCalled, folder)
	case strings.HasPrefix(newFolder, folder+"/"):
		return nil, refusal.Refuse(msgFolderIntoItself, folder)
	case !cn.PageNamed(newFolder + "/page"):
		return nil, cn.UnsafeRefusal(user, newFolder+"/page", newFolder, true)
	case !cn.PageNamed(folder + "/page"):
		return nil, refusal.RefuseAs(refusal.RefusedNotFound, msgNoFolder, folder) // a name with a line break, as PageNamed
	}
	pages, listErr := cn.folderPages(context.Background(), folder)
	if listErr != nil && !storage.OnlySkipped(listErr) {
		return nil, listErr
	}
	var paths, taken []string
	moved, hidden := map[string]string{}, false
	for _, p := range pages {
		// A page user doesn't see is no page to them: a folder of a space
		// they aren't in is refused as one that isn't there.
		if !cn.CanSee(user, p.Slug) {
			hidden = true
			continue
		}
		n := newFolder + p.Slug[len(folder):]
		there, err := cn.folderMoveTarget(user, folder, p.Slug, n)
		if err != nil {
			return nil, err
		}
		if there {
			taken = append(taken, n)
		}
		paths = append(paths, p.Path)
		moved[p.Slug] = n
	}
	switch {
	case len(paths) == 0:
		return nil, refusal.RefuseAs(refusal.RefusedNotFound, msgNoFolder, folder)
	case hidden:
		// spaces/ itself, say: it holds the spaces of others too.
		return nil, refusal.Refuse(MsgFolderMoveNotYours, folder)
	case listErr != nil:
		return nil, cn.folderUnread(folder, listErr)
	}
	if len(taken) > 0 {
		return nil, refusal.RefuseAs(refusal.RefusedExists, msgFolderMovePagesExist, strings.Join(taken, ", "))
	}
	if err := cn.MovePullsRefused(user, moved); err != nil {
		return nil, err
	}
	if err := cn.UploadsRefused(moved); err != nil {
		return nil, err
	}
	if err := cn.checkReaders(moved, yes); err != nil {
		if pe, ok := refusal.RefusalOf(err); ok {
			return nil, refusal.Refuse(msgFolderNothingMoved, pe)
		}
		return nil, err
	}
	return paths, nil
}

// folderMoveTarget: whether a page is at n already, where the page slug
// of folder, which user sees, moves to; refused where user may not change
// either (one they see and may not change says why: a space they read
// alone; anywhere else the refusal names no place), where n can't be a
// page, or where the store couldn't say whether one is there.
func (cn *Content) folderMoveTarget(user access.Asker, folder, slug, n string) (bool, error) {
	for _, s := range []string{slug, n} {
		if cn.ReadOnly(user, s) && cn.PageNamed(s) {
			return false, refusal.RefuseSaid(refusal.RefusedReadOnly, cn.ReadOnlyWhy(user, s))
		} else if !cn.CanWrite(user, s) {
			return false, refusal.Refuse(MsgFolderMoveNotYours, folder)
		}
	}
	if !cn.PageNamed(n) {
		return false, refusal.Refuse(msgFolderMoveCantBePage, n)
	}
	return cn.pageThere(context.Background(), n)
}

// folderUnread: the refusal of a folder's move whose listing skipped what
// it couldn't read (err, logged: it names the entries, which the refusal
// doesn't), so that no page of the folder is left behind.
func (cn *Content) folderUnread(folder string, err error) error {
	oplog.Logf("the move of %s/ is refused: %v", folder, err)
	return refusal.Refuse(MsgFolderMoveUnread, folder)
}

// MoveFolderOp moves every page in the folder, links following, in one
// commit (MoveFolder); what they held uncommitted is committed first, once
// the move may be made.
// Returns the (slug, new slug) moves, the files whose links changed of
// those user sees (as RenamePageOp), and how many pages had text kept.
func (cn *Content) MoveFolderOp(user access.Asker, folder, newFolder, suffix, yes string) (moves [][2]string, changed []string, kept int, err error) {
	folder, newFolder = entryName(folder), entryName(newFolder)
	paths, err := cn.CheckFolderMove(user, folder, newFolder, yes)
	if err != nil {
		return nil, nil, 0, err
	}
	return cn.MoveFolderPages(user, folder, newFolder, suffix, paths)
}

// MoveFolderPages: MoveFolderOp of the pages' files (paths) its check gave.
func (cn *Content) MoveFolderPages(user access.Asker, folder, newFolder, suffix string, paths []string) (moves [][2]string, changed []string, kept int, err error) {
	folder, newFolder = entryName(folder), entryName(newFolder)
	keep := func() (err error) {
		kept, err = cn.KeepPendingPages(paths, folder+"/")
		return err
	}
	moves, changed, err = cn.MoveFolder(user, folder, newFolder, commitwords.FolderMoved.Say(folder, newFolder)+suffix, keep)
	return moves, cn.SeenFiles(user, changed), kept, err
}

// tagPlan: what renaming a tag would change.
type tagPlan struct {
	Old, name string // old lowercase, name as it will be written
	merges    bool   // the new name is in use (the two become one)
	owners    []access.Owner
	pages     []tagPage
	tasks     int // the tasks it changes in the files user sees (SeesFile)
}

// tagPage: a page whose text the rename changes, and the stamp of the
// read its text comes from, which its write expects.
type tagPage struct {
	pagefiles.PageFile
	text string
	at   storage.Stamp
}

// VisibleSlugs: the pages of the plan user may see.
func (p *tagPlan) VisibleSlugs(cn *Content, user access.Asker) []string {
	var out []string
	for _, page := range p.pages {
		if cn.CanSee(user, page.Slug) {
			out = append(out, page.Slug)
		}
	}
	return out
}

// tagChange: a task's tags, title and description with the tag renamed;
// changed: any differs.
func tagChange(t *access.Task, old, name string) (changed bool) {
	tags, tagged := tasklogic.RenamedTags(t.Tags, old, name)
	t.Tags, changed = tags, tagged
	for _, field := range []*string{&t.Title, &t.Description} {
		if n := tasksyntax.RenameTagInText(*field, old, name); n != *field {
			*field, changed = n, true
		}
	}
	return changed
}

// CheckTagRename: why user can't rename the tag, if not; else what it changes.
// A tag user sees on anything shared (a task, an embed on a page) is one
// name for all, so the rename reaches every place user writes in
// (OwnersWritten, CanWrite): their own, the main space and the made spaces
// they are in. Nothing of a place they aren't in is written: its tasks and
// pages keep the old tag, and whether it has the tag changes nothing of
// what the rename does. A tag only user sees stays theirs: another user's
// private tag of that name is another tag. A tag user doesn't see at all
// is refused as one that doesn't exist, and what user is told counts only
// what they see.
func (cn *Content) CheckTagRename(user access.Asker, tag, newName string, merge bool) (*tagPlan, error) {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	return cn.checkTagRenameLocked(user, tag, newName, merge)
}

// checkTagRenameLocked: CheckTagRename, under the task files' lock, which
// the caller holds (and RenameTagOp holds on to while it writes, so where
// user writes is asked as it is when the files are written).
func (cn *Content) checkTagRenameLocked(user access.Asker, tag, newName string, merge bool) (*tagPlan, error) {
	old, name, err := cleanTagRename(tag, newName)
	if err != nil {
		return nil, err
	}
	notFound := refusal.RefuseAs(refusal.RefusedNotFound, msgTagRenameNoTag)
	files, err := cn.readTagFiles()
	if err != nil {
		return nil, err
	}
	seen, shared, taken := cn.tagSeenInTasks(user, files, old, name)
	pages := cn.IterPages()
	texts, pageSeen, pageShared, err := cn.tagSeenInPages(user, pages, old)
	if err != nil {
		return nil, err
	}
	seen, shared = seen || pageSeen, shared || pageShared
	if !seen {
		return nil, notFound
	}
	plan := &tagPlan{Old: old, name: name, owners: cn.TagOwners(user, shared)}
	plan.merges = taken && strings.ToLower(name) != old
	if plan.merges && !merge {
		return nil, refusal.RefuseAs(refusal.RefusedExists, msgTagRenameMerges, name, old)
	}
	if !cn.tagPlanChanges(user, plan, texts, files, shared) {
		return nil, refusal.RefuseAs(refusal.RefusedUnchanged, msgTagRenameUnchanged, name)
	}
	return plan, nil
}

// cleanTagRename: the tag to rename, lower case, and its new name, or why
// either can't be.
func cleanTagRename(tag, newName string) (old, name string, err error) {
	olds, names := taskmodel.CleanTags([]string{tag}), taskmodel.CleanTags([]string{newName})
	if len(olds) == 0 {
		return "", "", refusal.Refuse(msgTagRenameWhich)
	}
	if len(names) == 0 {
		return "", "", refusal.Refuse(msgTagRenameNewEmpty)
	}
	// What would end an embed's value, or a line (mdtext.HasLineBreak: the
	// clean-up makes a hyphen of some, not of U+001C-U+001E), in every page
	// the name is written into.
	if strings.ContainsAny(names[0], "[],|=") || mdtext.HasLineBreak(newName) {
		return "", "", refusal.Refuse(msgTagRenameBadName)
	}
	return strings.ToLower(olds[0]), names[0], nil
}

// tagFileTasks: the tasks of one owner's file (at path), as a tag's
// rename reads them.
type tagFileTasks struct {
	owner access.Owner
	path  string
	tasks []*access.Task
}

// readTagFiles: every owner's tasks, strictly read, for a tag's rename.
func (cn *Content) readTagFiles() ([]tagFileTasks, error) {
	var files []tagFileTasks
	all, err := cn.TaskFiles.Files(cn.TaskFiles.EveryOwner())
	if err != nil {
		return nil, unlistedTaskFiles(err)
	}
	for _, f := range all {
		tasks, err := cn.TaskFiles.ReadStrict(f.Path)
		if err != nil {
			return nil, err
		}
		files = append(files, tagFileTasks{f.Owner, f.Path, tasks})
	}
	return files, nil
}

// tagSeenInTasks: whether user sees the tag old on a task (seen), on a task
// not of a personal owner (shared), and the new name on one (taken).
func (cn *Content) tagSeenInTasks(user access.Asker, files []tagFileTasks, old, name string) (seen, shared, taken bool) {
	for _, f := range files {
		for _, t := range f.tasks {
			// By the file's owner (a task read from its file doesn't say whose
			// it is); an ended space's tasks are seen by no one (SeesTasksAt).
			tags, visible := tasksyntax.TaskTagsLower(t), cn.SeesTasksAt(user, cn.OwnerPlace(f.owner))
			seen = seen || visible && tags[old]
			shared = shared || visible && !f.owner.Personal() && tags[old]
			taken = taken || visible && tags[strings.ToLower(name)]
		}
	}
	return seen, shared, taken
}

// tagSeenInPages: the pages' texts, each with the stamp of its read, and
// whether user sees an embed of the tag old on one (seen), on one not
// their own (shared). A page that can't be read refuses the rename,
// never read as one without the tag.
func (cn *Content) tagSeenInPages(user access.Asker, pages []pagefiles.PageFile, old string) (texts []tagPage, seen, shared bool, err error) {
	texts = make([]tagPage, len(pages))
	for i, p := range pages {
		text, at, err := cn.PageStore().Read(context.Background(), path.Clean(p.Slug))
		if err != nil {
			oplog.Logf("rename of tag #%s: %v", old, err)
			return nil, false, false, refusal.Refuse(msgRenamePageUnreadable)
		}
		texts[i] = tagPage{p, text, at}
		// A group's page shows shared tasks, as a shared page does: only a
		// user's own page makes a tag theirs alone.
		where := cn.PlaceOf(p.Slug)
		private := !where.Shared() && !where.ForMembers()
		for _, params := range pagefiles.PageTasksEmbeds(text) {
			if tasksyntax.EmbedUsesTag(params, old) && cn.CanSee(user, p.Slug) {
				seen, shared = true, shared || !private
			}
		}
	}
	return texts, seen, shared, nil
}

// tagOwners: whose tasks a rename of a tag user sees writes.
func (cn *Content) TagOwners(user access.Asker, shared bool) []access.Owner {
	owners := []access.Owner{taskmodel.SharedOwner}
	if cn.PrivateFolder(user) != "" {
		// A tag of their own alone: their own tasks, personal and their
		// private spaces', if those are there for them (the store's owners).
		owners = nil
		if cn.HasPrivate(user) {
			owners = slices.DeleteFunc(cn.TaskFiles.Owners(user), func(o access.Owner) bool { return !o.Private() })
		}
	}
	if shared {
		owners = cn.OwnersWritten(user)
	}
	return owners
}

// tagPlanChanges: the plan's pages and its owners' tasks with the tag
// renamed; whether anything changes.
func (cn *Content) tagPlanChanges(user access.Asker, plan *tagPlan, texts []tagPage, files []tagFileTasks, shared bool) bool {
	old, name := plan.Old, plan.name
	for _, p := range texts {
		if (shared || cn.OwnPrivate(user, p.Slug)) && cn.CanWrite(user, p.Slug) {
			if n := tasksyntax.RenameTagInText(p.text, old, name); n != p.text {
				plan.pages = append(plan.pages, tagPage{p.PageFile, n, p.at})
			}
		}
	}
	changes := len(plan.pages) > 0
	for _, f := range files {
		if slices.Contains(plan.owners, f.owner) {
			for _, t := range f.tasks {
				if tagChange(t, old, name) {
					changes = true
					if cn.SeesFile(user, f.path) { // not another user's, nor a list's for some user is none of
						plan.tasks++
					}
				}
			}
		}
	}
	return changes
}

// tagRename: what a rename did, as far as its user may see: the tasks
// changed and the pages' slugs.
type tagRename struct {
	Name   string
	Merged bool
	Tasks  int
	Pages  []string
}

// RenameTagOp renames a tag: on tasks (open, closed, archived), in
// [[tasks: …]] embeds (tag=, new=) and in links to /tasks (?tag=), in one
// landing of user's over the places they write in (tagPlan's owners and
// pages): one commit, as the rename is one change of a name every one of
// those places shares, all or none. Not a list, which is no tag
// (RenameListOp). merge: go on when the new name is in use. Every tasks
// file and page is read before anything is written, so one that can't be
// read changes nothing; each write expects the stamp of the read its text
// comes from, so a page or a task file changed after it refuses the
// rename, nothing written (renameTagChanged), never written over; text
// not yet in git is committed first. Not the tags in pages' frontmatter:
// those sort pages.
func (cn *Content) RenameTagOp(user access.Asker, tag, newName string, merge bool, suffix string) (*tagRename, error) {
	if err := cn.MayWriteTasks(user); err != nil { // a tag's rename writes tasks: whoever may write them
		return nil, err
	}
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	plan, err := cn.checkTagRenameLocked(user, tag, newName, merge)
	if err != nil {
		return nil, err
	}
	done := &tagRename{Name: plan.name, Merged: plan.merges, Tasks: plan.tasks, Pages: plan.VisibleSlugs(cn, user)}
	all, err := cn.TaskFiles.Files(plan.owners)
	if err != nil {
		return nil, unlistedTaskFiles(err)
	}
	tasks, unread, err := cn.TaskFiles.PlanFilesLocked(all, func(_ access.Owner, t *access.Task) bool { return tagChange(t, plan.Old, plan.name) })
	if err == nil && unread != nil {
		err = unlistedTaskFiles(unread) // never read as a file without the tag
	}
	if err != nil {
		return nil, tasksChangedMeanwhile(err)
	}
	if err := cn.catchUpTaskFiles(tasks); err != nil {
		return nil, err
	}
	err = cn.landTagRename(user, plan, tasks, suffix)
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return nil, err
	}
	return done, err
}

// catchUpTaskFiles: the task store's CatchUp (catchUpTasks) of the task
// files tasks writes, planned (TaskFiles.PlanFilesLocked: a tag's
// rename, the links a move re-points) by an operation under the task
// files' lock, as every task write does before it writes (writeLocked):
// another writer's text not yet in a version is committed in their name
// first, never taken into this operation's commit. Nothing asked where
// no task file is written; refused where the writers can't be read. The
// catch-up commits a file as it lies, so the stamp the plan expects
// stays.
func (cn *Content) catchUpTaskFiles(tasks taskfiles.TaskLanding) error {
	var paths []string
	for _, w := range tasks.Writes {
		paths = append(paths, filepath.Join(cn.Cfg.Data, filepath.FromSlash(w.Rel))) // as WikiRel reads it
	}
	if cn.TaskFiles.CatchUp == nil || len(paths) == 0 {
		return nil
	}
	return cn.TaskFiles.CatchUp(paths)
}

// landTagRename: the landing of plan's pages, each expecting its read's
// stamp, and its task files (tasks, planned under the task files' lock
// the caller holds), by user, what the pages held uncommitted kept first;
// the view of the tasks held while they are placed (tasks.Placing).
func (cn *Content) landTagRename(user access.Asker, plan *tagPlan, tasks taskfiles.TaskLanding, suffix string) error {
	files := make([]fileLand, len(plan.pages))
	paths := make([]string, len(plan.pages))
	for i, p := range plan.pages {
		files[i], paths[i] = fileLand{path: p.Path, text: &plan.pages[i].text, at: p.at}, p.Path
	}
	keep := func() error {
		_, err := cn.KeepPendingPages(paths, "pages before renaming #"+plan.Old)
		return err
	}
	msg := commitwords.TagRenamed.Say(plan.Old, plan.name) + suffix
	if plan.merges {
		msg = commitwords.TagMerged.Say(plan.Old, plan.name) + suffix
	}
	_, landed, err := cn.landFiles(user, files, fileWrites{first: keep, tasks: tasks}, store.Landing{User: user.Name, Message: msg})
	if tasks.Settle != nil {
		tasks.Settle(landed.d, err)
	}
	if cn.ChangedMeanwhile(err) {
		return cn.renameTagChanged(plan, err)
	}
	return err
}

// renameTagChanged: a tag's rename the store found a file of not as it
// was read (err), nothing written: refused as the first page whose stamp
// isn't its read's changed meanwhile; where none is, a task file changed
// (errTasksChangedMeanwhile), logged.
func (cn *Content) renameTagChanged(plan *tagPlan, err error) error {
	oplog.Logf("rename of tag #%s: %v", plan.Old, err)
	for _, p := range plan.pages {
		if at, err := cn.pageStamp(p.Slug); err != nil || at != p.at {
			return refusal.RefuseAs(refusal.RefusedConflict, msgPageChangedMeanwhile, p.Slug)
		}
	}
	return errTasksChangedMeanwhile
}

// errTasksChangedMeanwhile: a write with tasks (a tag's rename, an undo)
// the store refused as a task file changed since its read, nothing
// written: a conflict, which names no file.
var errTasksChangedMeanwhile = refusal.RefuseAs(refusal.RefusedConflict, msgTasksChangedMeanwhile)

// tasksChangedMeanwhile: err of a task write's plan, a task file that
// changed between two of its reads (taskfiles.ErrChanged) said as
// errTasksChangedMeanwhile.
func tasksChangedMeanwhile(err error) error {
	if errors.Is(err, taskfiles.ErrChanged) {
		return errTasksChangedMeanwhile
	}
	return err
}
