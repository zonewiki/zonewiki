// A tag's rename, in pages and tasks alike: what it would change, asked of
// each file's owner (CheckTagRename, tagPlan), then written in one commit
// per store (RenameTagOp, landTagRename). The door every write goes through is
// placelanding.go.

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
	pagespkg "zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	sharedpkg "zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	taskspkg "zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
)

// tagPlan: what renaming a tag would change.
type tagPlan struct {
	Old, name string // old lowercase, name as it will be written
	merges    bool   // the new name is in use (the two become one)
	owners    []access.Owner
	pages     []tagPage
	tasks     int  // the tasks it changes in the files user sees (SeesFile)
	kept      bool // a task or page user sees but can't change keeps the tag
	// settings: the tabs' filters and "Tags of a new task" it changes, and
	// how many it leaves.
	settings *taskspkg.TagSettings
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
// they are in. A tab's filter or a "Tags of a new task" names the tag as an
// embed does, a shared list's or All tasks' as one on a shared page, and
// is renamed where user may change it (PlanTagSettings); the new name in
// one alone is no merge. Nothing of a place they aren't in is written: its tasks and
// pages keep the old tag, and whether it has the tag changes nothing of
// what the rename does. A tag only user sees stays theirs: another user's
// private tag of that name is another tag. A tag user doesn't see at all
// is refused as one that doesn't exist, and what user is told counts only
// what they see. What they see but can't change (a space they only read)
// keeps the old tag too, which the rename says (kept), or is refused as
// where nothing else has it. Only what user sees is read: the task files of the
// owners whose tasks they see (SeesTasksAt) and the pages they may read
// (CanSee, listed over SeenScope alone); a listing of those that fails,
// or one of those pages, task files or registries that can't be read, refuses it,
// nothing written in any store. A file of a place they don't see is never
// read, so whether it can be changes nothing, and is never named.
func (cn *Content) CheckTagRename(user access.Asker, tag, newName string, merge bool) (*tagPlan, error) {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	return cn.checkTagRenameLocked(user, tag, newName, merge)
}

// TagSettingsKept: how many tabs' filters and "Tags of a new task" that user
// sees name tag and would keep it in a rename, whatever the new name, as
// they may not change them (PlanTagSettings): asked before a rename, of the
// registries alone, no task or page read. Asked by a view, so without the
// task files' lock, as readers are: it waits for no write in progress. One
// of those that can't be read is an error, never none kept.
func (cn *Content) TagSettingsKept(user access.Asker, tag string) (int, error) {
	olds := taskmodel.CleanTags([]string{tag})
	if len(olds) == 0 {
		return 0, nil
	}
	old := strings.ToLower(olds[0])
	// Any other name counts the same: whether one fits is not in Kept. A
	// letter more is another however tags are cleaned up.
	plan, err := cn.PlanTagSettings(user, cn.tagSeenOwners(user, cn.TaskFiles.EveryOwner()), old, old+"x")
	if err != nil {
		return 0, err
	}
	return plan.Kept, nil
}

// checkTagRenameLocked: CheckTagRename, under the task files' lock, which
// the caller holds (and RenameTagOp holds on to while it writes, so where
// user writes is asked as it is when the files are written).
func (cn *Content) checkTagRenameLocked(user access.Asker, tag, newName string, merge bool) (*tagPlan, error) {
	old, name, err := cleanTagRename(tag, newName)
	if err != nil {
		return nil, err
	}
	use, err := cn.readTagUse(user, old, name)
	if err != nil {
		return nil, err
	}
	if !use.seen {
		return nil, refusal.RefuseAs(refusal.RefusedNotFound, pagespkg.MsgTagRenameNoTag)
	}
	plan := &tagPlan{Old: old, name: name, owners: cn.TagOwners(user, use.shared), settings: use.settings}
	changes := cn.tagPlanChanges(user, plan, use.texts, use.files, use.shared) || use.settings.Changed > 0
	plan.merges = use.taken && strings.ToLower(name) != old
	if err := plan.refused(changes, merge); err != nil {
		return nil, err
	}
	return plan, nil
}

// tagUse: what user sees that may name a tag to rename, as read for it:
// the tasks, the pages' texts, the settings with what the rename makes of
// them; whether any names it (seen), one that isn't theirs alone does
// (shared), and a task has the new name (taken).
type tagUse struct {
	files               []tagFileTasks
	texts               []tagPage
	settings            *taskspkg.TagSettings
	seen, shared, taken bool
}

// readTagUse: the tagUse of the tag old (lowercase) for its rename to name
// by user; what can't be read or listed refuses it.
func (cn *Content) readTagUse(user access.Asker, old, name string) (*tagUse, error) {
	files, owners, err := cn.readTagFiles(user)
	if err != nil {
		return nil, err
	}
	// A listing of the pages that fails refuses the rename, never read as
	// no page naming the tag: the tasks renamed, the pages left with it.
	pages, err := cn.SeenPagesStrict(user, "")
	if err != nil {
		oplog.Logf("rename of tag #%s: %v", old, err)
		return nil, refusal.Refuse(sharedpkg.MsgRenamePagesUnlisted)
	}
	texts, pageSeen, pageShared, err := cn.tagSeenInPages(pages, old)
	if err != nil {
		return nil, err
	}
	settings, err := cn.PlanTagSettings(user, owners, old, name)
	if err != nil {
		return nil, err
	}
	seen, shared, taken := tagSeenInTasks(files, old, name)
	return &tagUse{files: files, texts: texts, settings: settings, taken: taken,
		seen: seen || pageSeen || settings.Seen, shared: shared || pageShared || settings.Shared}, nil
}

// refused: why the plan isn't made, nil where it is: changes, whether it
// changes anything (tagPlanChanges, its settings); merge, whether the user
// said yes to a name in use.
func (p *tagPlan) refused(changes, merge bool) error {
	switch { // before a merge is offered that would change nothing
	case !changes && (p.kept || p.settings.Kept > 0):
		return refusal.RefuseAs(refusal.RefusedReadOnly, pagespkg.MsgTagRenameReadOnly)
	case !changes && p.settings.Misfits > 0:
		return refusal.Refuse(pagespkg.MsgTagRenameBadName)
	case p.merges && !merge:
		return refusal.RefuseAs(refusal.RefusedExists, pagespkg.MsgTagRenameMerges, p.name, p.Old)
	case !changes:
		return refusal.RefuseAs(refusal.RefusedUnchanged, pagespkg.MsgTagRenameUnchanged, p.name)
	}
	return nil
}

// cleanTagRename: the tag to rename, lower case, and its new name, or why
// either can't be.
func cleanTagRename(tag, newName string) (old, name string, err error) {
	olds, names := taskmodel.CleanTags([]string{tag}), taskmodel.CleanTags([]string{newName})
	if len(olds) == 0 {
		return "", "", refusal.Refuse(pagespkg.MsgTagRenameWhich)
	}
	if len(names) == 0 {
		return "", "", refusal.Refuse(pagespkg.MsgTagRenameNewEmpty)
	}
	// What would end an embed's value, or a line (mdtext.HasLineBreak: the
	// clean-up makes a hyphen of some, not of U+001C-U+001E), in every page
	// the name is written into; and a backslash at its end, which would make
	// the pipe after it there the name's own (tasksyntax.FilterParts).
	if strings.HasSuffix(names[0], `\`) || strings.ContainsAny(names[0], "[],|=") || mdtext.HasLineBreak(newName) {
		return "", "", refusal.Refuse(pagespkg.MsgTagRenameBadName)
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

// readTagFiles: the tasks of every owner whose tasks user sees
// (tagSeenOwners: owners, one without a task among them), strictly read,
// for a tag's rename.
func (cn *Content) readTagFiles(user access.Asker) (files []tagFileTasks, owners []access.Owner, err error) {
	owners = cn.tagSeenOwners(user, cn.TaskFiles.EveryOwner())
	all, err := cn.TaskFiles.Files(owners)
	if err != nil {
		return nil, nil, taskspkg.UnlistedTaskFiles(err)
	}
	for _, f := range all {
		tasks, err := cn.TaskFiles.ReadStrict(f.Path)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, tagFileTasks{f.Owner, f.Path, tasks})
	}
	return files, owners, nil
}

// tagSeenOwners: of owners, those whose tasks user sees (SeesTasksAt, by
// the place of their files: an ended space's are seen by no one).
func (cn *Content) tagSeenOwners(user access.Asker, owners []access.Owner) []access.Owner {
	return slices.DeleteFunc(slices.Clone(owners), func(o access.Owner) bool {
		return !cn.SeesTasksAt(user, cn.OwnerPlace(o))
	})
}

// tagSeenInTasks: whether the tag old is on a task of files (those the
// asker sees, readTagFiles: seen), on one not of a personal owner
// (shared), and the new name on one (taken).
func tagSeenInTasks(files []tagFileTasks, old, name string) (seen, shared, taken bool) {
	for _, f := range files {
		for _, t := range f.tasks {
			tags := tasksyntax.TaskTagsLower(t)
			seen = seen || tags[old]
			shared = shared || !f.owner.Personal() && tags[old]
			taken = taken || tags[strings.ToLower(name)]
		}
	}
	return seen, shared, taken
}

// tagSeenInPages: the pages' texts (those the asker sees,
// SeenPagesStrict), each with the stamp of its read, and whether an embed
// of the tag old is on one (seen), on one not their own (shared). A page
// that can't be read refuses the rename, never read as one without the
// tag.
func (cn *Content) tagSeenInPages(pages []pagefiles.PageFile, old string) (texts []tagPage, seen, shared bool, err error) {
	texts = make([]tagPage, len(pages))
	for i, p := range pages {
		text, at, err := cn.PageStore().Read(context.Background(), path.Clean(p.Slug))
		if err != nil {
			oplog.Logf("rename of tag #%s: %v", old, err)
			return nil, false, false, refusal.Refuse(sharedpkg.MsgRenamePageUnreadable)
		}
		texts[i] = tagPage{p, text, at}
		// A group's page shows shared tasks, as a shared page does: only a
		// user's own page makes a tag theirs alone.
		where := cn.PlaceOf(p.Slug)
		private := !where.Shared() && !where.ForMembers()
		for _, params := range pagefiles.PageTasksEmbeds(text) {
			if tasksyntax.EmbedUsesTag(params, old) {
				seen, shared = true, shared || !private
			}
		}
	}
	return texts, seen, shared, nil
}

// TagOwners: whose tasks a rename of a tag user sees writes, among those
// readTagFiles reads: OwnersWritten asks SeesTasksAt, a user's private
// spaces are those their settings keep, and the shared owner alone is
// for who has no private folder (Zonewiki itself; a visitor writes no
// task, MayWriteTasks).
func (cn *Content) TagOwners(user access.Asker, shared bool) []access.Owner {
	owners := []access.Owner{taskmodel.SharedOwner()}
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
// renamed; whether anything changes, and in plan.kept whether a page or
// task that names a shared tag stays as user may not change it. texts and
// files are only what user sees, so neither tells of anything else.
func (cn *Content) tagPlanChanges(user access.Asker, plan *tagPlan, texts []tagPage, files []tagFileTasks, shared bool) bool {
	for _, p := range texts {
		n := tasksyntax.RenameTagInText(p.text, plan.Old, plan.name)
		if n == p.text || !shared && !cn.OwnPrivate(user, p.Slug) {
			continue
		}
		if cn.CanWrite(user, p.Slug) {
			plan.pages = append(plan.pages, tagPage{p.PageFile, n, p.at})
		} else {
			plan.kept = true
		}
	}
	changes := len(plan.pages) > 0
	for _, f := range files {
		changed := f.renamed(plan.Old, plan.name)
		if changed == 0 {
			continue
		}
		written, sees := slices.Contains(plan.owners, f.owner), cn.SeesFile(user, f.path) // not another user's, nor a list's for some user is none of
		changes = changes || written
		switch {
		case written && sees:
			plan.tasks += changed
		case shared && sees:
			plan.kept = true
		}
	}
	return changes
}

// renamed: how many of f's tasks the tag's rename changes (tagChange, made
// in f's own copies).
func (f tagFileTasks) renamed(old, name string) (changed int) {
	for _, t := range f.tasks {
		if tagChange(t, old, name) {
			changed++
		}
	}
	return changed
}

// tagRename: what a rename did, as far as its user may see: the tasks
// changed and the pages' slugs.
type tagRename struct {
	Name   string
	Merged bool
	Tasks  int
	Pages  []string
	// InPart: made in some stores only (a landing across stores whose
	// later part didn't land, pagefiles.MadeInPart): "later", the rest
	// landed at the next start; "left", a file there changed meanwhile
	// and keeps the old tag; "unsure", what was written there isn't
	// committed nor known to be there for good (pages.TagRenamedInPartSaid
	// says each);
	// "" made whole.
	InPart string
	// Kept: tasks or pages user sees but can't change keep the old tag
	// (tagPlan's kept).
	Kept bool
	// Settings: the tabs' filters and "Tags of a new task" changed;
	// SettingsKept: those user sees that keep the old tag, as they can't
	// change them or the new name doesn't fit there.
	Settings, SettingsKept int
	// Commits: the commits it made, one per store it reached (a sequence's
	// parts with a version); 1 where it landed as one.
	Commits int
	// Written: the files it wrote that its user sees (seenWritten).
	Written []string
}

// RenameTagOp renames a tag: on tasks (open, closed, archived), in
// [[tasks: …]] embeds (tag=, new=) and in links to /tasks (?tag=), in the
// tabs' filters and "Tags of a new task" they may change (tagPlan's
// settings), in one landing of user's over the places they write in
// (tagPlan's owners and pages): one commit per store, as the rename is one change of a name
// every one of those places shares, all or none in each store and, across
// stores, finished forward at the start where a stop came between them
// (landTagRename). Not a list, which is no tag
// (RenameListOp). merge: go on when the new name is in use. Every tasks
// file and page is read before anything is written, so one that can't be
// read changes nothing; each write expects the stamp of the read its text
// comes from, so a page or a task file changed after it refuses the
// rename, nothing written (renameTagChanged), never written over (a
// file changed between two stores' parts: the parts before it made,
// answered as made in part, tagRename's InPart); text
// not yet in git is committed first. Not the tags in pages' frontmatter:
// those sort pages.
func (cn *Content) RenameTagOp(ph sharedpkg.PagesHeld, user access.Asker, tag, newName string, merge bool, suffix commitwords.Subject) (*tagRename, error) {
	if err := cn.CheckHeld(ph, "RenameTagOp"); err != nil {
		return nil, err
	}
	if err := cn.MayWriteTasks(user); err != nil { // a tag's rename writes tasks: whoever may write them
		return nil, err
	}
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	plan, err := cn.checkTagRenameLocked(user, tag, newName, merge)
	if err != nil {
		return nil, err
	}
	done := &tagRename{Name: plan.name, Merged: plan.merges, Tasks: plan.tasks, Pages: plan.VisibleSlugs(cn, user), Kept: plan.kept,
		Settings: plan.settings.Changed, SettingsKept: plan.settings.Kept + plan.settings.Misfits}
	all, err := cn.TaskFiles.Files(plan.owners)
	if err != nil {
		return nil, taskspkg.UnlistedTaskFiles(err)
	}
	byOwner := map[access.Owner][]string{} // the tasks each owner's files change, for the trailers of its store's part
	tasks, unread, err := cn.TaskFiles.PlanFilesLocked(all, func(o access.Owner, t *access.Task) bool {
		changed := tagChange(t, plan.Old, plan.name)
		if changed {
			byOwner[o] = append(byOwner[o], t.ID)
		}
		return changed
	})
	if err == nil && unread != nil {
		err = taskspkg.UnlistedTaskFiles(unread) // never read as a file without the tag
	}
	if err != nil {
		return nil, tasksChangedMeanwhile(err)
	}
	if tasks, err = cn.withTagSettings(user, plan.settings, tasks); err != nil {
		return nil, tasksChangedMeanwhile(err)
	}
	if err := cn.CatchUpTaskFiles(tasks); err != nil {
		return nil, err
	}
	err = cn.landTagRename(ph, user, plan, tasks, cn.tagTasksOfRels(all, byOwner, tasks.Touched.IDs()), suffix, done)
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return nil, err
	}
	return done, err
}

// withTagSettings: tasks, the task files' part of a tag's rename or an
// undo, with the registries settings changes in the same landing, last (RegistriesLast), so
// that each store has one version of it; refused, tasks are settled.
func (cn *Content) withTagSettings(user access.Asker, settings *taskspkg.TagSettings, tasks taskfiles.TaskLanding) (taskfiles.TaskLanding, error) {
	regs, err := cn.PendTagSettings(user, settings)
	if err == nil {
		tasks, err = cn.TaskFiles.WithPendingLocked(tasks, regs...)
	}
	if err != nil {
		if tasks.Settle != nil {
			tasks.Settle(storage.Landed{}, err)
		}
		return taskfiles.TaskLanding{}, err
	}
	return cn.TaskFiles.RegistriesLast(tasks), nil
}

// tagTasksOfRels: the tasks of touched (in its order) that the task files
// of all among rels change (byOwner: the ids of each owner's), for the
// trailers of a tag rename's part (store.Sequence's Tasks). An owner's
// files all lie in one store, so a part naming any of them names all of
// its tasks.
func (cn *Content) tagTasksOfRels(all []taskfiles.File, byOwner map[access.Owner][]string, touched []string) func(rels []string) []string {
	return func(rels []string) []string {
		var ids []string
		for _, f := range all {
			if rel, ok := cn.WikiRel(f.Path); ok && slices.Contains(rels, filepath.ToSlash(rel)) {
				ids = append(ids, byOwner[f.Owner]...)
			}
		}
		return slices.DeleteFunc(slices.Clone(touched), func(id string) bool { return !slices.Contains(ids, id) })
	}
}

// landTagRename: the landing of plan's pages, each expecting its read's
// stamp, and its task files (tasks, planned under the task files' lock
// the caller holds), by user, what the pages held uncommitted kept first;
// the view of the tasks held while they are placed (tasks.Placing).
// Where its files lie in several stores (the main space's and a made
// space's) it lands as a sequence of the kind SequenceTag: one part per
// store, each a rewrite (every part gains), each in the same words and
// marked Zone-Step, naming the tasks of its own files (tasksOf), so a
// stop between two parts leaves the tag renamed in some stores, finished
// forward at the start; in one store (always with SQLite) as one
// landing, as before. done: its Commits noted, and its InPart where a
// sequence was made in part, that error logged, and returned only where a
// part isn't committed (partUncommitted).
func (cn *Content) landTagRename(ph sharedpkg.PagesHeld, user access.Asker, plan *tagPlan, tasks taskfiles.TaskLanding, tasksOf func([]string) []string, suffix commitwords.Subject, done *tagRename) error {
	files := make([]sharedpkg.FileLand, len(plan.pages))
	paths := make([]string, len(plan.pages))
	for i, p := range plan.pages {
		files[i], paths[i] = sharedpkg.FileLand{Path: p.Path, Text: &plan.pages[i].text, At: p.at}, p.Path
	}
	keep := func() error {
		_, err := cn.KeepPendingPages(ph, paths, "pages before renaming #"+plan.Old)
		return err
	}
	words := commitwords.TagRenamed.Say(plan.Old, plan.name)
	if plan.merges {
		words = commitwords.TagMerged.Say(plan.Old, plan.name)
	}
	seq := &store.Sequence{Kind: store.SequenceTag, Say: func(store.SequencePart) commitwords.Subject { return words }, Tasks: tasksOf}
	_, landed, err := cn.LandFiles(ph, files, sharedpkg.FileWrites{First: keep, Tasks: tasks, Sequence: seq}, store.Landing{User: user.Name, Message: words + suffix})
	if tasks.Settle != nil {
		tasks.Settle(landed.D, err)
	}
	done.Commits, done.Written = partsCommitted(landed.Sequence), cn.seenWritten(user, landed.D)
	if done.InPart = tagInPart(landed.Sequence, err); done.InPart != "" {
		oplog.Logf("rename of tag #%s made in part: %v", plan.Old, err)
		return partUncommitted(landed.Sequence, err)
	}
	if cn.ChangedMeanwhile(err) {
		return cn.renameTagChanged(plan, err)
	}
	return err
}

// partsCommitted: how many parts of s made a version; 1 where it landed as
// one (not committed, that is its error).
func partsCommitted(s store.SequenceLanded) (n int) {
	if s.ID == "" {
		return 1
	}
	for _, d := range s.Parts {
		if d.Version != "" {
			n++
		}
	}
	return n
}

// partUncommitted: err, the answer of a sequence s made in part (a tag's
// rename's), where a part of it, whichever, is in place and not committed,
// which is said beside what isn't made; nil where every part made has its
// version, and where every part is in place.
func partUncommitted(s store.SequenceLanded, err error) error {
	if s.InPart(err) && errors.Is(err, storage.ErrNotCommitted) {
		return err
	}
	return nil
}

// leftUnsure: err ended the sequence s (a tag's rename's) at a later part
// that gains, written but not known to be there for good
// (storage.ErrUnsure): its files hold the change, uncommitted, and none is
// known to be changed. Not where a loss alone is so, which is in place.
func leftUnsure(s store.SequenceLanded, err error) bool {
	return len(s.Left) == 0 && errors.Is(err, storage.ErrChanged) && errors.Is(err, storage.ErrUnsure)
}

// tagInPart: what a tag rename landed as s answered with err left
// undone (tagRename's InPart): "" where it landed as one, or made whole
// (err nil, or in place uncommitted: SequenceLanded.InPart), or made
// nothing; "unsure" where a later part was written but isn't known to be
// there for good (leftUnsure), "left" where one was refused as a file
// changed, else "later".
func tagInPart(s store.SequenceLanded, err error) string {
	switch {
	case !s.InPart(err):
		return ""
	case leftUnsure(s, err):
		return "unsure"
	case len(s.Left) > 0 || errors.Is(err, storage.ErrChanged):
		return "left"
	}
	return "later"
}

// renameTagChanged: a tag's rename the store found a file of not as it
// was read (err), nothing written: refused as the first page whose stamp
// isn't its read's changed meanwhile; where none is, a task file changed
// (errTasksChangedMeanwhile), logged.
func (cn *Content) renameTagChanged(plan *tagPlan, err error) error {
	oplog.Logf("rename of tag #%s: %v", plan.Old, err)
	for _, p := range plan.pages {
		if at, err := cn.PageStamp(p.Slug); err != nil || at != p.at {
			return refusal.RefuseAs(refusal.RefusedConflict, pagespkg.MsgPageChangedMeanwhile, p.Slug)
		}
	}
	return errTasksChangedMeanwhile
}

// errTasksChangedMeanwhile: a write with tasks (a tag's rename, an undo)
// the store refused as a task file changed since its read, nothing
// written: a conflict, which names no file.
var errTasksChangedMeanwhile = refusal.RefuseAs(refusal.RefusedConflict, pagespkg.MsgTasksChangedMeanwhile)

// tasksChangedMeanwhile: err of a task write's plan, a task file that
// changed between two of its reads (taskfiles.ErrChanged) said as
// errTasksChangedMeanwhile.
func tasksChangedMeanwhile(err error) error {
	if errors.Is(err, taskfiles.ErrChanged) {
		return errTasksChangedMeanwhile
	}
	return err
}
