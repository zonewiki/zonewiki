// A private space made, renamed and removed (docs/spec/spaces.md):
// MakePrivateSpaceOp, PrivateSpaceTitleOp and RemovePrivateSpaceOp, and
// the plain lists a private space keeps (keepPlainLists). Moved out of
// spaceops.go, whose comment says what holds for every space operation.

package spaces

import (
	"context"
	"errors"
	"path"
	"path/filepath"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	pagespkg "zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// MayMakePrivateSpace: user may make private spaces of their own: a user
// of the wiki who writes in their personal space (not a viewer, not a
// visitor, nobody in a wiki not named yet, no connection not given
// Private). No setting forbids it: MayMakeSpace, which an admin narrows
// for made spaces, isn't asked.
func (sps *Spaces) MayMakePrivateSpace(user access.Asker) bool {
	home := sps.PrivateHomeSlug(user)
	return home != "" && sps.Writes(sps.PlaceOf(home), user)
}

// privateSpaceFile: the file of user's private space name as
// WriteSpaceFile and LockSpaceFile name it, ~<user>/<name>.
func privateSpaceFile(user, name string) string { return place.UserMark + user + "/" + name }

// privateSpaceNameRefused: why the space's name name (SpaceName) can't be
// a new private space's (MakeablePrivateSpaceName): index, its home
// page's, or home, its user's personal space's; nil where it can.
func privateSpaceNameRefused(name string) error {
	switch {
	case !place.PrivateSpaceName(name):
		return refusal.Refuse(msgPrivateSpaceIndex)
	case !place.MakeablePrivateSpaceName(name):
		return refusal.Refuse(msgPrivateSpaceHome)
	}
	return nil
}

// privateSpaceBack: Only me of name, no new private space's name (home,
// MakeablePrivateSpaceName) but a private space's (PrivateSpaceName),
// brings back one user had: its task folder holds the lists or tasks a
// Remove kept (OwnerHolds), as Remove's question says. A folder of
// Private of the name holding pages alone is no marker of one (any folder
// of hers may be called so); a task folder that can't be read is none.
func (sps *Spaces) privateSpaceBack(user, name string) bool {
	if place.MakeablePrivateSpaceName(name) || !place.PrivateSpaceName(name) {
		return false
	}
	sps.TaskFiles.Lock()
	defer sps.TaskFiles.Unlock()
	held, err := sps.OwnerHolds(taskmodel.PrivateSpaceOwner(user, name))
	return err == nil && held.Any()
}

// ownPrivateSpace: user has the private space name, its file read, and
// may make private spaces (MayMakePrivateSpace): what changing or removing
// it asks. By the space book in effect, so another user's is none.
func (sps *Spaces) ownPrivateSpace(user access.Asker, name string) bool {
	return sps.MayMakePrivateSpace(user) && sps.Settings().Spaces().PrivateSpace(user.Name, name)
}

// MakePrivateSpaceOp makes the private space nameText of user, for user
// alone (MayMakePrivateSpace): its file, .zone/spaces/~<user>/<name>,
// with the title (its name where empty). The name is a space's name, not
// index (its home's), nor home unless it brings one back
// (privateSpaceBack), and checked against user's own private spaces
// alone, never a made space's or another user's, so nothing said tells
// of another's. A folder of Private of the name becomes the space as it
// is, nothing moved, and its home is made at the first visit
// (EnsurePrivateHome); only its pages' plain list names that named
// user's personal lists are first written as addresses (keepPlainLists).
// No line in .zone/spaces.log: the file is its user's. Returns the name.
func (sps *Spaces) MakePrivateSpaceOp(ph shared.PagesHeld, user access.Asker, nameText, title string) (string, error) {
	if err := sps.CheckHeld(ph, "MakePrivateSpaceOp"); err != nil {
		return "", err
	}
	if !sps.MayMakePrivateSpace(user) {
		return "", refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
	}
	name, err := SpaceNameOf(nameText)
	if err == nil && !sps.privateSpaceBack(user.Name, name) {
		err = privateSpaceNameRefused(name)
	}
	if err == nil {
		err = sps.spaceFilesAway()
	}
	if err != nil {
		return "", err
	}
	have := false
	write := func(f *settingsfile.File) bool {
		have = strings.TrimSpace(f.Text()) != ""
		return !have
	}
	// First what writing the file would refuse, writing nothing (the
	// title, a file in the way), then the pages, then the file.
	err = sps.setPrivateTitle(user.Name, name, title, func(f *settingsfile.File) bool { write(f); return false })
	if err == nil && !have {
		err = sps.keepPlainLists(ph, user, name)
	}
	if err == nil && !have {
		err = sps.setPrivateTitle(user.Name, name, title, write)
	}
	if have {
		return "", refusal.RefuseAs(refusal.RefusedExists, msgPrivateSpaceHave, name)
	}
	return name, err
}

// keepPlainLists: before user's folder of Private name becomes their
// private space name, where a plain list name means the space's own list,
// each embed's plain name on its pages that names one of user's personal
// lists, and none of the folder's own _tasks/ (the space's lists, kept
// from before a Remove, which the name meant then), is written as
// private/<list>, which names the same list in both (tasksyntax.RewriteListRefs, as
// a page's move keeps its lists: listsKept). An address, a name of no
// list, a link and code stay. One landing by user, all or none
// (WritePagesOp); none where nothing changes. Under the task files' lock,
// so the registries stay as read; a page or registry that can't be read
// refuses, naming it, with nothing written; a page changed after its read
// refuses it too (its write expects the read's stamp), never written
// over, and the space isn't made.
func (sps *Spaces) keepPlainLists(ph shared.PagesHeld, user access.Asker, name string) error {
	sps.TaskFiles.Lock()
	defer sps.TaskFiles.Unlock()
	pages, err := sps.keepPlainListsFind(user, name, func(string) {})
	if err != nil || len(pages) == 0 {
		return err
	}
	_, err = sps.WritePagesOp(ph, user, pagespkg.PagesWrite{Pages: pages, AsIs: true,
		Message: commitwords.PrivateListsPointed.Say(name), What: "pages before making the private space " + name})
	return err
}

// keepPlainListsFind: what keepPlainLists would write, nothing written:
// the pages of user's folder of Private name with a plain list name of
// theirs (not of the folder's own _tasks/), each with its text with those
// written as private/<list> and the stamp of the read it comes from
// (read through the store), found told each such name as it is met. A
// page or registry that can't be read refuses, naming it (never "none").
// The caller holds the task files' lock.
func (sps *Spaces) keepPlainListsFind(user access.Asker, name string, found func(list string)) ([]pagespkg.PageWrite, error) {
	mine, space := taskmodel.UserOwner(user.Name), taskmodel.PrivateSpaceOwner(user.Name, name)
	folder, ok := sps.Layout().PrivateSpaceFolder(user.Name, name)
	if !ok {
		return nil, privateFolderRefused(name)
	}
	var regs [2]*taskfiles.Registry
	for i, o := range []access.Owner{mine, space} {
		reg, err := sps.TaskFiles.StrictRegistry(o)
		if err != nil {
			return nil, sps.privateListsUnread(folder, err)
		}
		regs[i] = reg
	}
	keep := func(ref string, _ access.Owner, link bool) string {
		a := tasksyntax.ParseListAddress(ref)
		if link || a.Space != "" || regs[0].Find(a.Name) == nil || regs[1].Find(a.Name) != nil {
			return ref
		}
		found(a.Name)
		return tasksyntax.ListRefOn(mine, a.Name, space)
	}
	pages, err := sps.privateFolderPages(folder)
	if err != nil {
		return nil, err
	}
	var writes []pagespkg.PageWrite
	for _, page := range pages {
		if sps.ListsHome(page.Slug) != mine {
			continue
		}
		text, at, err := sps.PageStore().Read(context.Background(), page.Slug)
		if err != nil {
			oplog.Logf("only me of %s: %v", folder, err)
			return nil, sps.privateListsUnread(folder, access.UnreadableTasks(page.Slug+".md"))
		}
		if n := tasksyntax.RewriteListRefs(text, mine, keep); n != text {
			writes = append(writes, pagespkg.PageWrite{Slug: page.Slug, Text: n, At: at})
		}
	}
	return writes, nil
}

// privateFolderPages: the pages of folder, the folder of a user's
// private space name (PrivateSpaceFolder), every one of them by the
// store's listing (Names) of the folder its user's folders are in, those
// the layout reads as below it (PrivateFolderHolds: under OneStore in any
// case of its name, as PlaceOf reads a path; under SpaceStores its store's
// as spelled). A listing that isn't whole refuses Only me with nothing
// written, logged with what it skipped: a page left out would keep a
// plain list name that the space then reads as its own; but for one that
// skipped only folders of other names (privateSkipsElsewhere), whose
// pages none moves.
func (sps *Spaces) privateFolderPages(folder string) ([]pagefiles.PageFile, error) {
	l := sps.Layout()
	top, name := path.Dir(folder), path.Base(folder)
	var pages []pagefiles.PageFile
	err := sps.PageStore().Names(context.Background(), storage.Under(top), func(slug string) bool {
		if l.PrivateFolderHolds(folder, slug) {
			pages = append(pages, pagefiles.PageFile{Path: filepath.Join(sps.Cfg.Data, filepath.FromSlash(slug)+".md"), Slug: slug})
		}
		return true
	})
	if err != nil {
		oplog.Logf("only me of %s: %v", folder, err)
	}
	if err != nil && !privateSkipsElsewhere(err, top, name) {
		return nil, refusal.RefuseAs(refusal.RefusedConflict, msgPrivatePagesUnlisted, folder)
	}
	return pagefiles.SortPages(pages), nil
}

// privateSkipsElsewhere: err, the listing of the folder top, skipped
// folders only (a skipped page's place isn't known), each below a folder
// of top not called name in any case.
func privateSkipsElsewhere(err error, top, name string) bool {
	sk, ok := storage.SkippedOf(err)
	if !ok || len(sk.Entries) != len(sk.Folders) {
		return false
	}
	for _, f := range sk.Folders {
		rest, in := strings.CutPrefix(f, top+"/")
		if first, _, _ := strings.Cut(rest, "/"); !in || first == "" || strings.EqualFold(first, name) {
			return false
		}
	}
	return true
}

// privateListsUnread: Only me of folder refused, nothing written, for the
// file err names (UnreadableTasks), which can't be read.
func (sps *Spaces) privateListsUnread(folder string, err error) error {
	var unread access.UnreadableTasks
	if !errors.As(err, &unread) {
		return err
	}
	oplog.Logf("only me of %s: %v", folder, err)
	return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, folder, string(unread))
}

// setPrivateTitle: the title (its name where empty) written into the file
// of user's private space name where write says so of the file as it is
// (empty where there is none), and taken up. Refused: a title that is no
// space's (SpaceTitleBad), a file there that can't be read, and a file
// to be made where its key is claimed (privateKeyClaimed: an adopt cut
// off in its switch, a folder on the disk).
func (sps *Spaces) setPrivateTitle(user, name, title string, write func(f *settingsfile.File) bool) error {
	defer sps.TakeSpacesNow()
	return sps.writePrivateTitle(user, name, title, write, sps.privateKeyClaimed, sps.WriteSpaceFile)
}

// writePrivateTitle: setPrivateTitle, not taken up, through put
// (WriteSpaceFile, or the held one: adoptPrivateFile), claimed
// (nil: nothing) asked of the space's key, under the file's lock, where
// the file is to be made.
func (sps *Spaces) writePrivateTitle(user, name, title string, write func(f *settingsfile.File) bool, claimed func(key string) error,
	put func(file string, read func(path string) people.Space, edit func(f *settingsfile.File, was people.Space), after func() error) error) error {
	if title = strings.TrimSpace(title); title == "" {
		title = name
	}
	if people.SpaceTitleBad(title) {
		return refusal.Refuse(msgSpaceTitleBad)
	}
	key, keyed := sps.Layout().PrivateSpaceFolder(user, name)
	var cut error
	read := func(path string) people.Space { return people.ReadPrivateSpace(path, user, name) }
	err := put(privateSpaceFile(user, name), read, func(f *settingsfile.File, _ people.Space) {
		if claimed != nil && keyed && strings.TrimSpace(f.Text()) == "" {
			if cut = claimed(key); cut != nil {
				return
			}
		}
		if write(f) {
			f.Set("", "title", title)
		}
	}, nil)
	if cut != nil {
		oplog.Logf("the private space %s isn't made, its name counts as taken: %v", key, cut)
		return refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
	}
	return err
}

// PrivateSpaceTitleOp gives user's private space name the title (its name
// where empty), for user alone: another user's, or one taken away
// meanwhile, is a space that isn't there (ErrNotFound).
func (sps *Spaces) PrivateSpaceTitleOp(user access.Asker, name, title string) error {
	if !sps.ownPrivateSpace(user, name) {
		return refusal.ErrNotFound
	}
	gone := false
	err := sps.setPrivateTitle(user.Name, name, title, func(f *settingsfile.File) bool {
		gone = strings.TrimSpace(f.Text()) == ""
		return !gone
	})
	if gone {
		return refusal.ErrNotFound
	}
	return err
}

// RemovePrivateSpaceOp takes user's private space name away, for user
// alone: its file and nothing else, so its folder and pages stay, a folder
// of their Private, theirs alone as before, and its task lists close with
// it (SeesTasksAt: no one's while it has no file), their files left in its
// folder for Only me of the name to bring back. Asked first (AskError),
// with confirmed the yes to that question (its Digest, of the space's
// name too, so a yes to another space of the same title is none), which
// names the lists and counts their open tasks, read strictly under the
// task files' lock and the file removed under it: the door holds the page
// lock, as every one that makes a list does, so none is made in between, and
// none after (MayWriteTasksAt asks the book waiting too). Another user's
// is a space that isn't there (ErrNotFound). Refused while a Share… of it
// is open, stopped or not told (spaceMoveNaming): the next start would
// share the space all the same, with its file gone.
func (sps *Spaces) RemovePrivateSpaceOp(ph shared.PagesHeld, user access.Asker, name, confirmed string) error {
	if err := sps.CheckHeld(ph, "RemovePrivateSpaceOp"); err != nil {
		return err
	}
	if !sps.ownPrivateSpace(user, name) {
		return refusal.ErrNotFound
	}
	if key, keyed := sps.Layout().PrivateSpaceFolder(user.Name, name); keyed && sps.Layout() == place.SpaceStores {
		if err := sps.spaceMoveNaming(storage.StoreKey(key)); err != nil {
			return err
		}
	}
	removed := false
	defer func() {
		if removed {
			sps.TakeSpacesNow() // ReloadMu: never under the task files' lock
		}
	}()
	sps.TaskFiles.Lock()
	defer sps.TaskFiles.Unlock()
	ask, err := sps.privateRemoveAsk(user, name)
	if err != nil {
		return err
	}
	if asked := (&shared.AskError{Said: ask, Facts: name}); confirmed != asked.Digest() {
		return asked
	}
	removed = true
	return sps.RemovePrivateSpaceFile(privateSpaceFile(user.Name, name))
}

// privateRemoveAsk: what removing user's private space name asks first,
// with the task lists that close with it and their open tasks, read
// strictly (OwnerHolds) with the task files' lock held: what can't be read
// refuses, naming it, never "no lists".
func (sps *Spaces) privateRemoveAsk(user access.Asker, name string) (said, error) {
	title := sps.PrivateSpaceTitle(user, name)
	ask := msgPrivateSpaceAsk.With(title)
	held, err := sps.OwnerHolds(taskmodel.PrivateSpaceOwner(user.Name, name))
	var unread access.UnreadableTasks
	switch {
	case errors.As(err, &unread):
		return ask, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, title, string(unread))
	case err != nil:
		return ask, err
	case held.OneLoose(): // a task in no list written past Zonewiki
		return msgPrivateSpaceTaskCloses.With(ask, listsSaid(held, true), name), nil
	case held.Any():
		return msgPrivateSpaceListsClose.With(ask, listsSaid(held, true), name), nil
	}
	return ask, nil
}

// privateFolderRefused: the refusal where the layout gives no folder to
// the private space name of a user (PrivateSpaceFolder's ok): its name's
// (privateSpaceNameRefused: home under SpaceStores), else none found;
// never nil, so no folder is never read as one.
func privateFolderRefused(name string) error {
	if err := privateSpaceNameRefused(name); err != nil {
		return err
	}
	return refusal.ErrNotFound
}
