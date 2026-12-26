// Page operations, Undo from Changes: what an undo asks, what it refuses,
// its plan's pages and uploads; the plan put together with the tasks' and
// applied is undo.go. The door every write goes through is placelanding.go.

package pages

import (
	"cmp"
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
)

// UndoMost: how many changes one undo takes.
// Open to the doors as a limit they keep to.
//
//zone:door
const UndoMost = 50

// undoCommit: a change an undo was asked to undo.
type undoCommit struct {
	Sha     storage.VersionAt // whole, in the plan's store
	subject string
}

// UndoAsk: what an undo was asked for, read and checked (undoAsked): the
// changes, the pages and uploads they changed with how each change changed
// each, the task files each change changed, and the lists' registries,
// apart from the files: a registry is never written back as a file is, only
// the settings a tag's rename changed in it go back. All of it is the user's to
// undo; whether it can be undone without losing anything is the plan's to
// say (planUndo).
// Open to content, which builds its undo on it.
//
//zone:door content
type UndoAsk struct {
	Commits []undoCommit                               // each in its own store: the stores an undo lands in (Stores)
	Files   []string                                   // the pages and uploads the changes changed, as first found
	How     map[string]map[string]byte                 // file → commit → A, M or D
	Uploads map[string]place.Place                     // of files, the uploads, with their places
	Tasks   map[storage.VersionAt][]history.FileChange // commit → the task files it changed
	Lists   map[storage.VersionAt][]history.FileChange // commit → the lists' registries it changed
}

// Changing: of the changes asked for, those that changed one of files
// (Tasks, Lists).
func (a *UndoAsk) Changing(files map[storage.VersionAt][]history.FileChange) []storage.VersionAt {
	var versions []storage.VersionAt
	for _, c := range a.Commits {
		if files[c.Sha] != nil {
			versions = append(versions, c.Sha)
		}
	}
	return versions
}

// Stores: the stores the changes were made in, each once, in key order:
// an undo plans and lands per store (a sequence where they are several).
func (a *UndoAsk) Stores() []storage.StoreKey {
	var keys []storage.StoreKey
	for _, c := range a.Commits {
		if !slices.Contains(keys, c.Sha.Store) {
			keys = append(keys, c.Sha.Store)
		}
	}
	slices.Sort(keys)
	return keys
}

// ShasIn: the changes made in the store key, by their commits.
func (a *UndoAsk) ShasIn(key storage.StoreKey) []string { return shasIn(a.Commits, key) }

// FilesIn: of Files, in their order, those a change made in the store
// key changed (a file lies in one store, as its changes do).
func (a *UndoAsk) FilesIn(key storage.StoreKey) []string {
	var files []string
	for _, rel := range a.Files {
		if slices.ContainsFunc(a.Commits, func(c undoCommit) bool { _, ok := a.How[rel][string(c.Sha.ID)]; return ok && c.Sha.Store == key }) {
			files = append(files, rel)
		}
	}
	return files
}

// shasIn: of commits, those made in the store key, by their hashes.
func shasIn(commits []undoCommit, key storage.StoreKey) []string {
	var shas []string
	for _, c := range commits {
		if c.Sha.Store == key {
			shas = append(shas, string(c.Sha.ID))
		}
	}
	return shas
}

// UndoVersions: the versions texts name, as an undo's door hands them in
// (the Undo on Changes, undo_changes), each a token of version form D
// (storage.ParseVersionAt, after its spaces and case are taken off), of
// the form alone: refused as no change where it isn't one, as asked to
// add the space where it names none on a wiki of several stores, and as
// an undo can't be asked (no history, none or too many) before any is
// read. Whether its store is the wiki's, can be opened, and has it is
// each change's to answer in its turn (UndoAsk.take: CommitOf), so that
// a store that isn't the wiki's answers exactly as one that hasn't the
// change, or that the reader can't see.
func (pg *Pages) UndoVersions(texts []string) ([]storage.VersionAt, error) {
	if !pg.Cfg.Caps.History {
		return nil, refusal.RefuseAs(refusal.RefusedNotFound, MsgPageNoHistory)
	}
	if len(texts) == 0 || len(texts) > UndoMost {
		return nil, refusal.Refuse(MsgUndoHowMany, UndoMost)
	}
	versions := make([]storage.VersionAt, len(texts))
	for i, text := range texts {
		v, ok := storage.ParseVersionAt(strings.ToLower(strings.TrimSpace(text)))
		if !ok {
			return nil, refusal.RefuseAs(refusal.RefusedNotFound, msgUndoNoChange, text)
		}
		if v.Store == "" && !slices.Contains(pg.HistoryKeys(), "") {
			return nil, refusal.RefuseAs(refusal.RefusedNotFound, msgUndoAddSpace, text)
		}
		versions[i] = v
	}
	return versions, nil
}

// UndoRefusedNames: the changes texts asked to undo, as an address that
// says again why not names them (Changes' undo_refused): at most one past
// what an undo takes (which says so), each by a prefix that names it with
// its store (a list door's token: Changes reads it back with no page to
// name the store), so the address stays short; a text that is no version
// as it came, cut alike.
// Open to the doors as a pure function, for that address.
//
//zone:door
func UndoRefusedNames(texts []string) []string {
	var out []string
	for _, text := range texts[:min(len(texts), UndoMost+1)] {
		if v, ok := storage.ParseVersionAt(strings.ToLower(strings.TrimSpace(text))); ok {
			out = append(out, v.Abbrev(12).String())
		} else {
			out = append(out, mdtext.RunePrefix(strings.TrimSpace(text), 12))
		}
	}
	return out
}

// undoAsked: the changes versions name, as what user asks to undo: each a
// change there is that user may undo (UndoRefusal), in one store or
// several (planned and landed per store). Every change is judged before
// the stores are compared (the plan's UploadsInOneStore), so a store user
// can't see, or that has no such change, answers exactly as a store that
// isn't the wiki's: as no change, never as a second space. A change named
// twice counts once.
func (pg *Pages) UndoAsked(user access.Asker, versions []storage.VersionAt) (*UndoAsk, error) {
	return pg.undoAskedOf(user, versions, undoWindowsOnce(func(key storage.StoreKey) history.RecentCommits {
		return pg.RecentCommits([]storage.StoreKey{key})
	}))
}

// undoWindowsOnce: recentOf, each store's window read once however many
// of its versions an ask names (a store's log read again for each would
// cost as many reads of it as versions named).
func undoWindowsOnce(recentOf func(storage.StoreKey) history.RecentCommits) func(storage.StoreKey) history.RecentCommits {
	windows := map[storage.StoreKey]history.RecentCommits{}
	return func(key storage.StoreKey) history.RecentCommits {
		r, ok := windows[key]
		if !ok {
			r = recentOf(key)
			windows[key] = r
		}
		return r
	}
}

// undoAskedOf: UndoAsked, recentOf the latest commits of a store
// (RecentCommits), asked of a version's store only once the version is
// one user sees: a store's window read for a version they can't see
// would tell by the time it takes that the store is there.
func (pg *Pages) undoAskedOf(user access.Asker, versions []storage.VersionAt, recentOf func(storage.StoreKey) history.RecentCommits) (*UndoAsk, error) {
	a := &UndoAsk{How: map[string]map[string]byte{}, Uploads: map[string]place.Place{}, Tasks: map[storage.VersionAt][]history.FileChange{},
		Lists: map[storage.VersionAt][]history.FileChange{}}
	for _, v := range versions {
		if err := a.take(pg, user, v, recentOf); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// take: the change the version v names, added to what is asked, or why
// user can't undo it (UndoRefusal; recentOf: the latest history.UndoWindow
// commits of a store, RecentCommits: none of a store whose history
// couldn't say, then every change of it is refused as too old).
func (a *UndoAsk) take(pg *Pages, user access.Asker, v storage.VersionAt, recentOf func(storage.StoreKey) history.RecentCommits) error {
	full, subject, ok := pg.CommitOf(v)
	if !ok {
		return refusal.RefuseAs(refusal.RefusedNotFound, msgUndoNoChange, v.String())
	}
	sha := string(full.ID)
	changes, mark := pg.undoFilesOf(v.Store, sha)
	if err := pg.UndoRefusal(user, v.String(), full, subject, mark, changes, func() bool { return recentOf(full.Store).Has(full) }); err != nil {
		return err
	}
	// Taken once, but only after it is judged: a hash two stores share
	// must not skip the judging of the second (it would answer for a
	// store the reader can't see).
	if slices.ContainsFunc(a.Commits, func(c undoCommit) bool { return c.Sha == full }) {
		return nil
	}
	for _, c := range changes {
		if _, isLists := pg.TaskFiles.ListsOwner(c.Path); isLists { // never one of a.Files: its text would be written back whole
			a.Lists[full] = append(a.Lists[full], c)
			continue
		}
		if _, isTasks := pg.TaskFiles.FileOwner(c.Path); isTasks {
			a.Tasks[full] = append(a.Tasks[full], c)
			continue
		}
		if pg.CarriedWith(user, c.Path, changes) {
			continue // the task's undo takes it back where the task goes
		}
		if p, _, isUpload := pg.UploadOf(c.Path); isUpload {
			a.Uploads[c.Path] = p
		}
		if a.How[c.Path] == nil {
			a.How[c.Path] = map[string]byte{}
			a.Files = append(a.Files, c.Path)
		}
		a.How[c.Path][sha] = c.Kind
	}
	a.Commits = append(a.Commits, undoCommit{full, subject})
	return nil
}

// undoFilesOf: every file the commit sha of the store key changed, with
// how, as an undo takes them (store.FilesOf: a move a removal and an
// addition, so it is refused as a page moved), and the commit's mark
// (a part of a move is refused by it); none for a merge, and where the
// history couldn't say: the undo of it is refused as of a change that
// isn't there.
func (pg *Pages) undoFilesOf(key storage.StoreKey, sha string) ([]history.FileChange, history.CommitMark) {
	ctx := context.Background()
	h, err := pg.HistoryIn(key)
	if err != nil {
		return nil, history.CommitMark{}
	}
	c, err := h.Change(ctx, storage.Version(sha))
	if err != nil || len(c.Parents) > 1 {
		return nil, history.CommitMark{}
	}
	return store.FilesOf(c), history.CommitMarkOfMessage(c.Message)
}

// SpacesLinksMessage: the second commit's message of the move into
// spaces/ (spacesCommits), the links re-pointed.
// Open to content's tests, which make such a commit.
//
//zone:door content_test
var SpacesLinksMessage = commitwords.FoldersRepointed.Say()

// repointedAtUpgrade: the commit whose subject is subject is the
// upgrade's second (spacesCommits), the links re-pointed to the folders
// moved into spaces/: no undo takes it back, which would point them where
// no page is. By its subject alone: one of a user's own that says just
// that can't be undone either, which loses nothing.
func repointedAtUpgrade(subject string) bool { return subject == string(SpacesLinksMessage) }

// windowOf: whose latest commits the undo window of the store key is,
// as MsgUndoTooOld says it: the wiki's for the store "" (the wiki kept
// whole), its space's for a space's own store.
func windowOf(key storage.StoreKey) string {
	if key == "" {
		return "the wiki's"
	}
	return "its space's"
}

// UndoRefusal: why user may not undo the commit sha (v: the version it was
// asked by; subject: its first line; mark: its trailers' (a part of a
// sequence is told by it alone); changes: every file it changed;
// recent: whether it is among its store's latest history.UndoWindow
// commits, asked only once user sees the commit), nil when they
// may. The one answer Changes' Undo (undoable) and an undo asked directly
// (UndoAsk.take) both give, so the button shows where the ask gets past
// it; the operation's task rules (MayUndoTask) may still refuse what the
// button offers: a commit that made a task someone else created is
// offered, and its undo, which would delete the task, refused where user
// may not delete it (mayDeleteTask).
// A commit with a file user doesn't see (as an undo writes it, on
// disk: CanSeePath; a task's file that went with its task, CarriedWith,
// goes back with it), or with none (an empty commit, a merge), is no
// change to them: answered as one that isn't there; but one whose every
// such file they see in its past (CanSeeInHistory: a task's files, of
// one not theirs to see there now) is refused in words, as Changes shows them
// all of it. Then it may be no part of a move across stores
// (movedPartRefusal), no upgrade's re-pointing
// of links, among the latest commits (an older one
// no list finds, and what changed since it isn't known cheaply: a page's
// History restores any version), of
// pages user may write, uploads they may put back (MayUndoUpload) and
// task files of places they write tasks in (MayWriteTasksAt), a list's
// registry alone where it says it renamed a tag (undoTagLists), and moving
// no page. Whether undoing would lose anything (a file changed since or
// not committed, a task not as the change left it, one user may not put
// back where it was) is no part of it: the operation asks that exactly
// (planUndo, TaskUndoLocked), the list from what it knows (undoneTogether).
func (pg *Pages) UndoRefusal(user access.Asker, v string, full storage.VersionAt, subject string, mark history.CommitMark, changes []history.FileChange, recent func() bool) error {
	none := refusal.RefuseAs(refusal.RefusedNotFound, msgUndoNoChange, v)
	if len(changes) == 0 {
		return none
	}
	gone, seen := pg.undoSeen(user, string(full.ID), changes, func(rel string) bool { return pg.CanSeePath(user, rel) })
	if !seen {
		return none
	}
	short := full.Short() // a list door's: the store with it, as Changes and history list it
	switch {
	case mark.SequenceUnreadable:
		return refusal.Refuse(msgUndoMarkUnreadable, short)
	case mark.Move != "":
		return pg.movedPartRefusal(short, subject, changes)
	case gone:
		return refusal.Refuse(msgUndoTaskGone, short)
	case repointedAtUpgrade(subject):
		return refusal.Refuse(msgUndoUpgrade, short)
	case !recent():
		return refusal.Refuse(MsgUndoTooOld, short, windowOf(full.Store), history.UndoWindow)
	}
	kinds := ""
	for _, c := range changes {
		if owner, ok := pg.undoTagLists(subject, c); ok {
			if err := pg.MayWriteTasksAt(user, pg.OwnerPlace(owner)); err != nil {
				return err
			}
			continue
		}
		page, err := pg.UndoFileRefusal(user, v, short, c, changes, none)
		if err != nil {
			return err
		}
		if page {
			kinds += string(c.Kind)
		}
	}
	if strings.Contains(kinds, "A") && strings.Contains(kinds, "D") {
		return refusal.Refuse(MsgUndoMovedPage, short)
	}
	return nil
}

// undoTagLists: c is a change of a list's registry (owner's) by a commit
// whose subject starts as a tag's rename or an undo does (of several
// changes too, ChangesUndone: "Undo "): one an undo may
// take back, setting by setting. The subject opens nothing: the undo's
// plan refuses one that changed anything else there (TagSettingsOfCommit).
func (pg *Pages) undoTagLists(subject string, c history.FileChange) (owner access.Owner, ok bool) {
	says := func(w commitwords.Word) bool { return w.StartsLike(subject) }
	if c.Kind != 'M' || !slices.ContainsFunc([]commitwords.Word{commitwords.TagRenamed, commitwords.TagMerged, commitwords.ChangeUndone}, says) {
		return access.Owner{}, false
	}
	return pg.TaskFiles.ListsOwner(c.Path)
}

// movedPartRefusal: the refusal of an undo of a part of a move across
// stores, its commit marked Zone-Move (short: its short hash; subject:
// its first line): undone alone, it would leave what moved in both
// places or in neither. In the words of what moved, by the part's files
// (changes): a list where a list's registry (ListsOwner) is among them
// or its subject says a list moved away (the old store's part, its task
// file alone), a task where all are task files; else by its subject a folder (also
// one whose part holds uploads alone), else a page (a page's move
// carries its uploads and its tasks' files with it). A part of a tag rename or of an undo
// (Zone-Step) is undone as any change.
func (pg *Pages) movedPartRefusal(short, subject string, changes []history.FileChange) error {
	tasks := true
	for _, c := range changes {
		if _, isLists := pg.TaskFiles.ListsOwner(c.Path); isLists {
			return refusal.Refuse(msgUndoMovedList, short)
		}
		tasks = tasks && taskfiles.IsTaskFile(c.Path)
	}
	switch {
	case commitwords.ListMovedAway.StartsLike(subject): // the old store's part: the list's task file alone
		return refusal.Refuse(msgUndoMovedList, short)
	case tasks:
		return refusal.Refuse(msgUndoMovedTask, short)
	case commitwords.FolderMovedAway.StartsLike(subject) || commitwords.FolderMovedHere.StartsLike(subject):
		return refusal.Refuse(msgUndoMovedFolder, short)
	}
	return refusal.Refuse(MsgUndoMovedPage, short)
}

// undoSeen: whether user sees every file of the commit sha's changes (as
// an undo writes it, or carried with its task), and gone: one of them in
// its past alone (only a task's files are read so: seesTaskFilesPast).
// seen false: one they see nowhere, checked no further. sees: CanSeePath
// of user (a test's swaps the settings between two files). All files of
// one set of settings (UnderOneSet), else a commit that each of two sets
// hides a file of could be undone, its message told.
func (pg *Pages) undoSeen(user access.Asker, sha string, changes []history.FileChange, sees func(rel string) bool) (gone, seen bool) {
	pg.UnderOneSet(user, func(*people.Settings) {
		gone, seen = false, true
		for _, c := range changes {
			if sees(c.Path) || pg.CarriedWith(user, c.Path, changes) {
				continue
			}
			if !pg.CanSeeInHistory(user, c.Path) {
				seen = false
				return
			}
			gone = true
		}
	})
	return gone, seen
}

// undoFileRefusal: why user may not undo the change c of a commit (short:
// its short hash; none: the refusal of a change that isn't there), nil
// when they may; page: c is a page's, whose kind tells a page moved.
func (pg *Pages) UndoFileRefusal(user access.Asker, v, short string, c history.FileChange, changes []history.FileChange, none error) (page bool, err error) {
	if owner, isTasks := pg.TaskFiles.FileOwner(c.Path); isTasks {
		return false, pg.MayWriteTasksAt(user, pg.OwnerPlace(owner))
	}
	if pg.CarriedWith(user, c.Path, changes) {
		return false, nil
	}
	slug, isPage := strings.CutSuffix(c.Path, ".md")
	if p, _, isUpload := pg.UploadOf(c.Path); isUpload {
		if !pg.Writes(p, user) {
			return false, refusal.RefuseSaid(refusal.RefusedReadOnly, pg.WriteRefused(user, p))
		}
		if !pg.MayUndoUpload(user, c.Path) {
			return false, none
		}
		return false, nil // its A and D are no page moved
	}
	named := access.NameRefused // no page's: another file
	if isPage {
		named = pg.NameFor(user, slug)
	}
	switch named {
	case access.NameKept:
		if !pg.CanWrite(user, slug) {
			return false, pg.RefuseNotWritable(user, slug, msgUndoNoChange.With(v))
		}
		return true, nil
	case access.NameUnseen: // before the store is asked, so it says the same whatever is there
		return false, pg.RefuseNotWritable(user, slug, msgUndoNoChange.With(v))
	case access.NameUnjudged:
		return false, pg.NameUnread(user, slug, slug)
	}
	what := msgUndoWhatFiles.With()
	if taskfiles.IsTaskFile(c.Path) {
		what = msgUndoWhatTaskFiles.With()
	}
	return false, refusal.Refuse(msgUndoOtherFiles, short, what)
}

// undoStep: a page or an upload an undo writes: its text or bytes before
// the changes, or nothing where they made it.
type undoStep struct {
	Slug, Path string
	Text       *string                 // nil: the page is taken away (an upload: with body nil)
	Body       func(w io.Writer) error // an upload's bytes from before, streamed from the history (CopyAt)
	Size       int64                   // body's bytes
	Upload     string                  // an upload: its path in the wiki, and its
	newest     string                  // latest commit, one of these changes
	store      storage.StoreKey        // the store the file and its changes are in
	At         storage.Stamp           // the stamp of the plan's read of it, which its write rests on
}

// UndoPlan: what an undo will do, worked out and not yet done (planUndo):
// the pages and uploads to write, what the uploads written back add to the
// wiki, the tasks to put back (TaskUndoPlan: whether each still is as the
// changes left it is asked when it is written, under the task files' lock),
// the lists' settings to put back (TagSettingsUndoPlan, asked likewise)
// and what the undo will say it did. Making it writes nothing, so it can
// be looked at; applyUndo does it.
// Open to content, which builds its undo on it.
//
//zone:door content
type UndoPlan struct {
	Commits []undoCommit // each in its store (UndoAsk's)
	Steps   []undoStep
	Grows   int64
	Tasks   []*tasklogic.TaskUndo
	Lists   []*tasklogic.TagSettingsUndo
	Done    *history.Undone
	parents map[[2]string]storage.Version // of a change (its store, its hash), its first parent: what was before it (parentOf)
	texts   map[undoText]undoTextRead     // the pages' texts from before, read together (readTexts)
	Unread  string                        // an upload whose bytes from before the history couldn't give as they were written (its body)
}

// parentOf: the version before the change sha of the store key, whose
// history h is (its first parent), asked of the history once per change;
// an error where it has none (the first) or the history couldn't say.
func (p *UndoPlan) parentOf(ctx context.Context, h storage.History, key storage.StoreKey, sha string) (storage.Version, error) {
	if v, ok := p.parents[[2]string{string(key), sha}]; ok {
		return v, nil
	}
	c, err := h.Change(ctx, storage.Version(sha))
	if err != nil {
		return "", err
	}
	if len(c.Parents) == 0 {
		return "", errors.New(c.ID.Short() + " has no version before it")
	}
	if p.parents == nil {
		p.parents = map[[2]string]storage.Version{}
	}
	p.parents[[2]string{string(key), sha}] = c.Parents[0]
	return c.Parents[0], nil
}

// undoText: a page's text in a store's history (UndoPlan.texts).
type undoText struct {
	store storage.StoreKey
	at    storage.At
}

// undoTextRead: what the history gave for an undoText: the text, or why it
// couldn't be read.
type undoTextRead struct {
	text string
	err  error
}

// readTexts: the texts of the pages among files (a's, the store key's)
// from before the changes, asked of the history at once (TextsAt), where
// history (UndoLookups) says what changed each since; without it nothing:
// before asks page by page. It refuses nothing: a text not read is kept
// with its error, which file refuses the page's undo with in its turn,
// after its checks (a page those refuse may have been read for nothing).
func (p *UndoPlan) readTexts(pg *Pages, a *UndoAsk, key storage.StoreKey, files []string, history history.FileHistory) {
	if history == nil {
		return
	}
	var ask []storage.At
	var h storage.History
	for _, rel := range files {
		ours, last := a.How[rel], history[rel]
		if _, isUpload := a.Uploads[rel]; isUpload || len(last) < len(ours) {
			continue
		}
		oldest := last[len(ours)-1]
		if how := ours[oldest]; how == 0 || how == 'A' {
			continue
		}
		in, parent, err := p.parentIn(pg, key, oldest)
		if err != nil {
			break // before asks again, and says so of the page it is of
		}
		h = in
		ask = append(ask, storage.At{Version: parent, Rel: rel})
	}
	if len(ask) == 0 {
		return
	}
	if p.texts == nil {
		p.texts = map[undoText]undoTextRead{}
	}
	err := h.TextsAt(context.Background(), ask, func(i int, text string, err error) bool {
		p.texts[undoText{key, ask[i]}] = undoTextRead{text, err}
		return true
	})
	if err == nil {
		return
	}
	// The history failed: at the first page not handed out, or once all
	// were, which the last doesn't pass for read then.
	for i, at := range ask {
		if _, ok := p.texts[undoText{key, at}]; !ok || i == len(ask)-1 {
			p.texts[undoText{key, at}] = undoTextRead{err: err}
		}
	}
}

// before: the page rel as it was before the change sha of the store key
// (its line ends "\n", TextAt), as readTexts read it where it did; an
// error where it can't be read (never an empty text in its place).
func (p *UndoPlan) before(pg *Pages, key storage.StoreKey, sha, rel string) (string, error) {
	h, parent, err := p.parentIn(pg, key, sha)
	if err != nil {
		return "", err
	}
	if read, ok := p.texts[undoText{key, storage.At{Version: parent, Rel: rel}}]; ok {
		return read.text, read.err
	}
	return h.TextAt(context.Background(), parent, rel)
}

// parentIn: the history of the store key, and what was before its change
// sha in it.
func (p *UndoPlan) parentIn(pg *Pages, key storage.StoreKey, sha string) (storage.History, storage.Version, error) {
	ctx := context.Background()
	h, err := pg.HistoryIn(key)
	if err != nil {
		return nil, "", err
	}
	parent, err := p.parentOf(ctx, h, key, sha)
	return h, parent, err
}

// Message: the undo's commit message, without what the door adds to it:
// each change by its hash alone, which its store, the undo's, needs no
// more of.
func (p *UndoPlan) Message() commitwords.Subject { return undoMessage(p.Commits) }

// MessageIn: the message of the undo's part in the store key (a
// sequence's, store.SequenceUndo): the changes made there; where none is
// (a part of task files alone), OthersUndone, naming none of them nor
// how many (another space's hashes, subjects and count are none of this
// one's history).
func (p *UndoPlan) MessageIn(key storage.StoreKey) commitwords.Subject {
	var in []undoCommit
	for _, c := range p.Commits {
		if c.Sha.Store == key {
			in = append(in, c)
		}
	}
	if len(in) == 0 {
		return commitwords.OthersUndone.Say()
	}
	return undoMessage(in)
}

// undoMessage: the message of an undo of commits.
func undoMessage(commits []undoCommit) commitwords.Subject {
	if len(commits) == 1 {
		return commitwords.ChangeUndone.Say(commits[0].Sha.ID.Short(), commits[0].subject)
	}
	shas := make([]string, len(commits))
	for i, c := range commits {
		shas[i] = c.Sha.ID.Short() // the hash alone: a commit message names no store
	}
	return commitwords.ChangesUndone.Say(strconv.Itoa(len(commits)), strings.Join(shas, " "))
}

// UploadsInOneStore: refused where the plan puts back uploads' bytes in
// more than one store (a sequence lands one part's bytes alone, first),
// in words that name no space; asked once every change is judged.
func (p *UndoPlan) UploadsInOneStore() error {
	var keys []storage.StoreKey
	for _, s := range p.Steps {
		if s.Body != nil && !slices.Contains(keys, s.store) {
			keys = append(keys, s.store)
		}
	}
	if len(keys) > 1 {
		return refusal.RefuseAs(refusal.RefusedConflict, msgUndoUploadsApart)
	}
	return nil
}

// LeftOut: the pages and uploads the plan writes that left takes (by
// its store and its rel: of a sequence's part that was left), by name,
// taken out of what its Done says was undone.
func (p *UndoPlan) LeftOut(left func(key storage.StoreKey, rel string) bool) []string {
	var names []string
	for _, s := range p.Steps {
		if left(s.store, cmp.Or(s.Upload, s.Slug+".md")) {
			names = append(names, s.Slug)
		}
	}
	not := func(list []string) []string {
		return slices.DeleteFunc(list, func(name string) bool { return slices.Contains(names, name) })
	}
	d := p.Done
	d.Back, d.Gone, d.FilesBack, d.FilesGone = not(d.Back), not(d.Gone), not(d.FilesBack), not(d.FilesGone)
	return names
}

// undoLook: a file of an undo as it was before the history was asked
// anything of it: its stamp (the zero one: not there), which its write
// rests on, or why it can't be looked at.
type undoLook struct {
	at     storage.Stamp
	upload *storage.FileInfo // an upload's, nil where it isn't there
	err    error
}

// there: a file was seen at the place.
func (l undoLook) there() bool { return l.upload != nil || !l.at.IsZero() }

// undoLookAt: the page or upload rel of a, looked at now.
func (pg *Pages) undoLookAt(a *UndoAsk, rel string) undoLook {
	if at, isUpload := a.Uploads[rel]; isUpload {
		info, err := pg.undoUploadNow(at, rel)
		return undoLook{upload: info, err: err}
	}
	at, err := pg.PageStamp(strings.TrimSuffix(rel, ".md"))
	if errors.Is(err, storage.ErrNotExist) {
		return undoLook{}
	}
	return undoLook{at: at, err: err}
}

// Files: the pages and uploads of a in the store key put in the plan
// (file), or why one can't be. Nothing holds back who edits a file by hand
// meanwhile, so the order is what keeps their edit: every file is looked at
// first, then the history is asked what of it isn't committed, then what
// changed it since. An edit made before the look is found by one of these;
// one after it fails the stamp the write rests on.
func (p *UndoPlan) Files(pg *Pages, a *UndoAsk, key storage.StoreKey) error {
	files := a.FilesIn(key)
	looks := make([]undoLook, len(files))
	for i, rel := range files {
		looks[i] = pg.undoLookAt(a, rel)
	}
	history, dirty, err := pg.UndoLookups(key, a.ShasIn(key), files)
	if err != nil {
		return err
	}
	p.readTexts(pg, a, key, files, history)
	for i, rel := range files {
		if err := p.file(pg, a, key, rel, looks[i], history, dirty); err != nil {
			return err
		}
	}
	return nil
}

// file: the page or upload rel in the plan, look what Files saw of it:
// nothing but the changes asked for changed it since the oldest of them,
// nothing in it is uncommitted (asked first: Files' order), and then what
// it was before that one (page, upload). A file there though the newest
// change removed it is in no version, also one the history doesn't name as
// uncommitted (.gitignore hides it): refused as uncommitted (notCommitted).
func (p *UndoPlan) file(pg *Pages, a *UndoAsk, key storage.StoreKey, rel string, look undoLook, history history.FileHistory, dirty Uncommitted) error {
	slug, path := strings.TrimSuffix(rel, ".md"), filepath.Join(pg.Cfg.Data, rel)
	_, isUpload := a.Uploads[rel]
	if isUpload {
		slug = rel // what the refusals name
		if look.err != nil {
			return look.err
		}
	}
	held, heldErr := dirty.Has(pg, rel, path)
	ours := a.How[rel]
	last, err := pg.undoLastOf(history, rel, len(ours))
	if err != nil {
		return err
	}
	for _, sha := range last {
		if _, is := ours[sha]; !is {
			return refusal.RefuseAs(refusal.RefusedConflict, MsgUndoChangedSince, slug)
		}
	}
	if len(last) != len(ours) {
		return refusal.RefuseAs(refusal.RefusedConflict, msgUndoHistoryLost, slug)
	}
	if heldErr != nil {
		return heldErr
	} else if held || ours[last[0]] == 'D' && look.there() {
		return pg.notCommitted(rel, slug, isUpload)
	}
	oldest := last[len(last)-1]
	if isUpload {
		return p.upload(pg, key, rel, path, last[0], oldest, ours[oldest] == 'A', look.upload)
	}
	return p.page(pg, key, rel, path, oldest, ours[oldest] == 'A', look)
}

// notCommitted: the refusal of an undo that would write over what the
// file rel (slug, as the refusals name it) holds and no version has: to
// be committed first, unless git ignores the file, which nothing commits.
func (pg *Pages) notCommitted(rel, slug string, isUpload bool) error {
	ignored, err := pg.GitIgnored(rel)
	switch {
	case err != nil:
		return shared.PendingUnknown(err)
	case len(ignored) > 0:
		return refusal.RefuseAs(refusal.RefusedConflict, msgUndoIgnored, slug)
	case isUpload:
		return refusal.RefuseAs(refusal.RefusedConflict, msgUndoFileUncommitted, rel)
	}
	return refusal.RefuseAs(refusal.RefusedConflict, MsgUndoPageUncommitted, slug)
}

// undoUploadNow: the upload rel of the place at as it is now, as the
// store has it (Files.Stat: no link on the way or at its place), nil
// where it isn't there; a refusal for a name no upload of it can have,
// and for what the store can't look at (logged), never "not there".
func (pg *Pages) undoUploadNow(at place.Place, rel string) (*storage.FileInfo, error) {
	if kept, ok := pg.UploadPath(at, pagefiles.BaseName(rel)); !ok || kept != rel {
		return nil, refusal.Refuse(msgUndoNotAnUpload, rel)
	}
	info, err := pg.FileStore().Stat(context.Background(), rel)
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return nil, nil
	case err != nil:
		oplog.Logf("an undo can't write %s: %v", rel, err)
		return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoFileUnwritable, rel) // nor through a link
	}
	return &info, nil
}

// upload: the upload rel (at path; now: as it is, nil where it isn't
// there) as it was before the change oldest: gone again where the changes
// added it, else its bytes from before, unless it already is so (SameAt:
// git compares, nothing is held). Its bytes are streamed from the history
// when they are written (CopyAt), never read whole here; its write rests
// on now's stamp.
func (p *UndoPlan) upload(pg *Pages, key storage.StoreKey, rel, path, newest, oldest string, added bool, now *storage.FileInfo) error {
	s := undoStep{Slug: rel, Path: path, Upload: rel, newest: newest, store: key}
	var size int64
	if now != nil {
		s.At, size = now.At, now.Size
	}
	if added {
		if now == nil {
			return nil
		}
		p.Steps = append(p.Steps, s)
		p.Done.FilesGone = append(p.Done.FilesGone, rel)
		return nil
	}
	h, parent, err := p.parentIn(pg, key, oldest)
	if err == nil {
		s.Size, err = h.SizeAt(context.Background(), parent, rel)
	}
	if err != nil {
		oplog.Logf("an undo can't read %s before %s: %v", rel, history.ShortID(oldest), err)
		return refusal.RefuseAs(refusal.RefusedConflict, MsgUndoFileUnreadable, rel)
	}
	if now != nil {
		same, err := h.SameAt(context.Background(), parent, rel)
		if err != nil {
			oplog.Logf("an undo can't compare %s with it before %s: %v", rel, history.ShortID(oldest), err)
			return refusal.RefuseAs(refusal.RefusedConflict, MsgUndoFileUnreadable, rel)
		}
		if same {
			return nil
		}
	}
	s.Body = func(w io.Writer) error {
		to := &undoBodyWriter{to: w}
		if err := h.CopyAt(context.Background(), parent, rel, to); err != nil {
			if to.err == nil { // the history's side: a write failure is no unread file
				p.Unread = cmp.Or(p.Unread, rel)
			}
			return err
		}
		return nil
	}
	p.Steps = append(p.Steps, s)
	p.Grows += s.Size - size
	p.Done.FilesBack = append(p.Done.FilesBack, rel)
	return nil
}

// undoBodyWriter: the writer an undo's upload body hands CopyAt, keeping
// the store's error (its temp write, a full disk, ErrBodySize), so a
// failure there is told from one reading the history.
type undoBodyWriter struct {
	to  io.Writer
	err error
}

func (u *undoBodyWriter) Write(b []byte) (int, error) {
	n, err := u.to.Write(b)
	if err != nil {
		u.err = err
	}
	return n, err
}

// page: the page rel (at path) as it was before the change oldest: gone
// again where the changes made it, else its text from before (line ends
// "\n", as the history's TextAt gives a page), unless it already is so.
// Refused where it isn't as look saw it.
func (p *UndoPlan) page(pg *Pages, key storage.StoreKey, rel, path, oldest string, made bool, look undoLook) error {
	slug := strings.TrimSuffix(rel, ".md")
	if look.err != nil {
		return look.err
	}
	current, at, err := pg.CurrentPageAt(context.Background(), slug)
	if err != nil {
		return err
	}
	if at != look.at {
		return refusal.RefuseAs(refusal.RefusedConflict, MsgUndoChangedSince, slug)
	}
	if made {
		if current == nil {
			return nil
		}
		if pg.IsProtected(slug) {
			return refusal.RefuseAs(refusal.RefusedProtected, msgPageHomeNotDeleted, slug)
		}
		p.Steps = append(p.Steps, undoStep{Slug: slug, Path: path, At: at, store: key})
		p.Done.Gone = append(p.Done.Gone, slug)
		return nil
	}
	before, err := p.before(pg, key, oldest, rel)
	if err != nil {
		oplog.Logf("an undo can't read %s before %s: %v", rel, history.ShortID(oldest), err)
		return refusal.RefuseAs(refusal.RefusedConflict, msgUndoTextUnreadable, slug)
	}
	if current != nil && *current == before {
		return nil
	}
	p.Steps = append(p.Steps, undoStep{Slug: slug, Path: path, Text: &before, At: at, store: key})
	p.Done.Back = append(p.Done.Back, slug)
	return nil
}

// UndoStampNow: the stamp step s's file has now (a page's, an upload's
// by the store's Files.Stat); the zero one where it isn't there.
func (pg *Pages) UndoStampNow(s undoStep) (storage.Stamp, error) {
	if s.Upload == "" {
		return pg.PageStamp(s.Slug)
	}
	info, err := pg.FileStore().Stat(context.Background(), s.Upload)
	return info.At, err
}

// UploadsAsLeft: ApplyUndo's check that each upload of
// plan is still as these changes left it (refused where one changed
// since, or holds what isn't committed, or git can't say). The history is
// asked as for the plan, by all its files of the store (UndoLookups): a few
// uploads of a large undo are then looked up at once, too.
func (pg *Pages) UploadsAsLeft(plan *UndoPlan) error {
	type lookups struct {
		history history.FileHistory
		dirty   Uncommitted
	}
	of, files := map[storage.StoreKey]lookups{}, map[storage.StoreKey][]string{} // each store's, asked once
	for _, s := range plan.Steps {
		files[s.store] = append(files[s.store], cmp.Or(s.Upload, s.Slug+".md"))
	}
	for _, s := range plan.Steps {
		if s.Upload == "" {
			continue
		}
		key := s.store
		if _, ok := of[key]; !ok {
			h, d, err := pg.UndoLookups(key, shasIn(plan.Commits, key), files[key])
			if err != nil {
				return err
			}
			of[key] = lookups{h, d}
		}
		history, dirty := of[key].history, of[key].dirty
		held, err := dirty.Has(pg, s.Upload, s.Path)
		if err != nil {
			return err
		}
		last, err := pg.undoLastOf(history, s.Upload, 1)
		if err != nil {
			return err
		}
		if len(last) != 1 || last[0] != s.newest || held {
			return refusal.RefuseAs(refusal.RefusedConflict, MsgUndoChangedSince, s.Upload)
		}
	}
	return nil
}

// UndoBatch: from how many files on an undo asks the history about all of
// them at once (undoFilesSince, Unversioned, readTexts) rather than file by file: an import
// undone is thousands of files, three git processes each; an old change of
// a few files would have its log read from it to HEAD for nothing.
// Open to content's tests, which undo as many files.
//
//zone:door content_test
const UndoBatch = 20

// UndoLookups: how an undo (UndoPlan.Files) asks, for files of the changes shas
// (rels, the store key's, as an undo's all are) by the versions shas,
// what changed each since and whether it holds what isn't committed: at
// once for more than UndoBatch files, else file by file (nil history,
// nil set). Where the history can't say what changed since or what isn't
// committed, an error: the undo is refused, nothing written (it would
// write over that text). What isn't committed is asked first: an edit
// committed by hand in between is then found by one of the two. It is asked
// of the files' spaces alone (undoScope). No shas: file by file too, as no store's
// history is named (an undo always has some).
func (pg *Pages) UndoLookups(key storage.StoreKey, shas, files []string) (history.FileHistory, Uncommitted, error) {
	if len(files) <= UndoBatch || len(shas) == 0 {
		return nil, nil, nil
	}
	ctx := context.Background()
	h, err := pg.HistoryIn(key)
	if err != nil {
		return nil, nil, err
	}
	held, heldErr := h.Unversioned(ctx, storage.UnversionedAsk{In: pg.undoScope(files)})
	since, err := undoFilesSince(ctx, h, shas)
	if err != nil {
		return nil, nil, err
	}
	if heldErr != nil {
		return nil, nil, shared.PendingUnknown(heldErr)
	}
	set := Uncommitted{}
	for _, u := range held {
		set[u.Rel] = true
	}
	return since, set, nil
}

// undoScope: the spaces the files rels lie in, whole, so that one that
// can't be read refuses no undo elsewhere; the whole wiki where it is one
// part, or for a file in none, which is never passed over.
func (pg *Pages) undoScope(rels []string) storage.Scope {
	var parts []string
	for _, rel := range rels {
		part, ok := pg.PartOf(filepath.Join(pg.Cfg.Data, filepath.FromSlash(rel)))
		if !ok || part == "" {
			return storage.Whole()
		}
		parts = append(parts, part)
	}
	slices.Sort(parts)
	return storage.Under(slices.Compact(parts)...)
}

// undoFilesSince: for every file, the versions that changed it from the
// newest to the oldest of shas, newest first, in one walk of the history
// (to its start where one of shas isn't in its line); nil where a merge
// is among them, which a log of one file simplifies and a whole one
// doesn't (then undoLastOf asks file by file). An error where the
// history couldn't give them.
func undoFilesSince(ctx context.Context, h storage.History, shas []string) (history.FileHistory, error) {
	left := map[string]bool{}
	for _, sha := range shas {
		left[sha] = true
	}
	since, merge := history.FileHistory{}, false
	err := h.Log(ctx, storage.LogAsk{In: storage.Whole(), Files: true}, func(c storage.Change) bool {
		if merge = len(c.Parents) > 1; merge {
			return false
		}
		for _, f := range c.Files {
			since[f.Rel] = append(since[f.Rel], string(c.ID))
		}
		delete(left, string(c.ID))
		return len(left) > 0
	})
	if err != nil || merge {
		return nil, err
	}
	return since, nil
}

// undoLastOf: the last n versions that changed rel, newest first, not
// across moves: from since where it is given (undoFilesSince), else from
// a log of rel; an error where the history couldn't give them.
func (pg *Pages) undoLastOf(since history.FileHistory, rel string, n int) ([]string, error) {
	if since != nil {
		last := since[rel]
		return last[:min(n, len(last))], nil
	}
	_, h, err := pg.HistoryOfRel(rel)
	if errors.Is(err, storage.ErrNotExist) {
		return nil, nil // a file in no store: no version changed it
	} else if err != nil {
		return nil, err
	}
	var last []string
	err = h.Log(context.Background(), storage.LogAsk{Rel: rel, Max: n}, func(c storage.Change) bool {
		last = append(last, string(c.ID))
		return true
	})
	if err != nil {
		return nil, err
	}
	return last, nil
}
