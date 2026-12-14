// Page operations, Undo from Changes: what an undo asks, what it refuses,
// its plan's pages and uploads; the plan put together with the tasks' and
// applied is undo.go. The door every write goes through is placelanding.go.

package content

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
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// UndoMost: how many changes one undo takes.
const UndoMost = 50

// undoCommit: a change an undo was asked to undo.
type undoCommit struct{ sha, subject string }

// undoAsk: what an undo was asked for, read and checked (undoAsked): the
// changes, the pages and uploads they changed with how each change changed
// each, and the task files each change changed. All of it is the user's to
// undo; whether it can be undone without losing anything is the plan's to
// say (planUndo).
type undoAsk struct {
	Commits []undoCommit
	Files   []string                        // the pages and uploads the changes changed, as first found
	How     map[string]map[string]byte      // file → commit → A, M or D
	uploads map[string]place.Place          // of files, the uploads, with their places
	Tasks   map[string][]history.FileChange // commit → the task files it changed
}

// shas: the changes, by their commits.
func (a *undoAsk) shas() []string {
	shas := make([]string, len(a.Commits))
	for i, c := range a.Commits {
		shas[i] = c.sha
	}
	return shas
}

// undoAsked: the changes versions name, as what user asks to undo: each a
// change there is that user may undo (undoRefusal). A change named twice
// counts once.
func (cn *Content) UndoAsked(user access.Asker, versions []string) (*undoAsk, error) {
	a := &undoAsk{How: map[string]map[string]byte{}, uploads: map[string]place.Place{}, Tasks: map[string][]history.FileChange{}}
	recent := cn.recentCommits()
	for _, v := range versions {
		if err := a.take(cn, user, v, recent); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// take: the change the version v names, added to what is asked, or why
// user can't undo it (undoRefusal; recent: the wiki's latest history.UndoWindow
// commits, recentCommits: none where the history couldn't say, then
// every change is refused as too old).
func (a *undoAsk) take(cn *Content, user access.Asker, v string, recent history.RecentCommits) error {
	sha, subject, ok := cn.CommitOf(strings.ToLower(strings.TrimSpace(v)))
	if !ok {
		return refusal.RefuseAs(refusal.RefusedNotFound, msgUndoNoChange, v)
	}
	if slices.ContainsFunc(a.Commits, func(c undoCommit) bool { return c.sha == sha }) {
		return nil
	}
	changes := cn.undoFilesOf(sha)
	if err := cn.undoRefusal(user, v, sha, subject, changes, recent.Has(sha)); err != nil {
		return err
	}
	for _, c := range changes {
		if _, isTasks := cn.TaskFiles.FileOwner(c.Path); isTasks {
			a.Tasks[sha] = append(a.Tasks[sha], c)
			continue
		}
		if cn.CarriedWith(user, c.Path, changes) {
			continue // the task's undo takes it back where the task goes
		}
		if p, _, isUpload := cn.UploadOf(c.Path); isUpload {
			a.uploads[c.Path] = p
		}
		if a.How[c.Path] == nil {
			a.How[c.Path] = map[string]byte{}
			a.Files = append(a.Files, c.Path)
		}
		a.How[c.Path][sha] = c.Kind
	}
	a.Commits = append(a.Commits, undoCommit{sha, subject})
	return nil
}

// undoFilesOf: every file the commit sha changed, with how, as an undo
// takes them (store.FilesOf: a move a removal and an addition, so it is
// refused as a page moved); none for a merge, and where the history
// couldn't say: the undo of it is refused as of a change that isn't there.
func (cn *Content) undoFilesOf(sha string) []history.FileChange {
	h := cn.HistoryStore()
	c, err := h.Change(context.Background(), storage.Version(sha))
	if err != nil || len(c.Parents) > 1 {
		return nil
	}
	return store.FilesOf(c)
}

// SpacesLinksMessage: the second commit's message of the move into
// spaces/ (spacesCommits), the links re-pointed.
var SpacesLinksMessage = commitwords.FoldersRepointed.Say()

// repointedAtUpgrade: the commit whose subject is subject is the
// upgrade's second (spacesCommits), the links re-pointed to the folders
// moved into spaces/: no undo takes it back, which would point them where
// no page is. By its subject alone: one of a user's own that says just
// that can't be undone either, which loses nothing.
func repointedAtUpgrade(subject string) bool { return subject == SpacesLinksMessage }

// undoRefusal: why user may not undo the commit sha (v: the version it was
// asked by; subject: its first line; changes: every file it changed;
// recent: it is among the wiki's latest history.UndoWindow commits), nil when they
// may. The one answer Changes' Undo (undoable) and an undo asked directly
// (undoAsk.take) both give, so the button shows where the ask gets past
// it; the operation's task rules (mayUndoTask) may still refuse what the
// button offers: a commit that made a task someone else created is
// offered, and its undo, which would delete the task, refused where user
// may not delete it (mayDeleteTask).
// A commit with a file user doesn't see (as an undo writes it, on
// disk: CanSeePath; a task's file that went with its task, CarriedWith,
// goes back with it), or with none (an empty commit, a merge), is no
// change to them: answered as one that isn't there; but one whose every
// such file they see in its past (CanSeeInHistoryAt: a task's files, of
// one not theirs to see there now) is refused in words, as Changes shows them
// all of it. Then it may be no upgrade's re-pointing
// of links, among the latest commits (an older one
// no list finds, and what changed since it isn't known cheaply: a page's
// History restores any version), of
// pages user may write, uploads they may put back (mayUndoUpload) and
// task files of places they write tasks in (MayWriteTasksAt), and moving
// no page. Whether undoing would lose anything (a file changed since or
// not committed, a task not as the change left it, one user may not put
// back where it was) is no part of it: the operation asks that exactly
// (planUndo, taskUndoLocked), the list from what it knows (undoneTogether).
func (cn *Content) undoRefusal(user access.Asker, v, sha, subject string, changes []history.FileChange, recent bool) error {
	none := refusal.RefuseAs(refusal.RefusedNotFound, msgUndoNoChange, v)
	if len(changes) == 0 {
		return none
	}
	gone, seen := cn.undoSeen(user, sha, changes)
	if !seen {
		return none
	}
	short := mdtext.RunePrefix(sha, 7)
	switch {
	case gone:
		return refusal.Refuse(msgUndoTaskGone, short)
	case repointedAtUpgrade(subject):
		return refusal.Refuse(msgUndoUpgrade, short)
	case !recent:
		return refusal.Refuse(msgUndoTooOld, short, history.UndoWindow)
	}
	kinds := ""
	for _, c := range changes {
		page, err := cn.UndoFileRefusal(user, v, short, c, changes, none)
		if err != nil {
			return err
		}
		if page {
			kinds += string(c.Kind)
		}
	}
	if strings.Contains(kinds, "A") && strings.Contains(kinds, "D") {
		return refusal.Refuse(msgUndoMovedPage, short)
	}
	return nil
}

// undoSeen: whether user sees every file of the commit sha's changes (as
// an undo writes it, or carried with its task), and gone: one of them in
// its past alone (only a task's files are read so: seesTaskFilesPast).
// seen false: one they see nowhere, checked no further.
func (cn *Content) undoSeen(user access.Asker, sha string, changes []history.FileChange) (gone, seen bool) {
	for _, c := range changes {
		if !cn.CanSeePath(user, c.Path) && !cn.CarriedWith(user, c.Path, changes) {
			if !cn.CanSeeInHistoryAt(user, c.Path, sha) {
				return gone, false
			}
			gone = true
		}
	}
	return gone, true
}

// undoFileRefusal: why user may not undo the change c of a commit (short:
// its short hash; none: the refusal of a change that isn't there), nil
// when they may; page: c is a page's, whose kind tells a page moved.
func (cn *Content) UndoFileRefusal(user access.Asker, v, short string, c history.FileChange, changes []history.FileChange, none error) (page bool, err error) {
	if owner, isTasks := cn.TaskFiles.FileOwner(c.Path); isTasks {
		return false, cn.MayWriteTasksAt(user, cn.OwnerPlace(owner))
	}
	if cn.CarriedWith(user, c.Path, changes) {
		return false, nil
	}
	slug, isPage := strings.CutSuffix(c.Path, ".md")
	if p, _, isUpload := cn.UploadOf(c.Path); isUpload {
		if !cn.Writes(p, user) {
			return false, refusal.RefuseSaid(refusal.RefusedReadOnly, cn.WriteRefused(user, p))
		}
		if !cn.mayUndoUpload(user, c.Path) {
			return false, none
		}
		return false, nil // its A and D are no page moved
	} else if !isPage || !cn.PageNamed(slug) {
		what := msgUndoWhatFiles.With()
		if tasksyntax.IsTaskFile(c.Path) {
			what = msgUndoWhatTaskFiles.With()
		}
		return false, refusal.Refuse(msgUndoOtherFiles, short, what)
	} else if !cn.CanWrite(user, slug) {
		return false, cn.RefuseNotWritable(user, slug, msgUndoNoChange.With(v))
	}
	return true, nil
}

// undoStep: a page or an upload an undo writes: its text or bytes before
// the changes, or nothing where they made it.
type undoStep struct {
	Slug, Path string
	Text       *string                 // nil: the page is taken away (an upload: with body nil)
	body       func(w io.Writer) error // an upload's bytes from before, streamed from the history (CopyAt)
	size       int64                   // body's bytes
	upload     string                  // an upload: its path in the wiki, and its
	newest     string                  // latest commit, one of these changes
	at         storage.Stamp           // the stamp of the plan's read of it, which its write rests on
}

// undoPlan: what an undo will do, worked out and not yet done (planUndo):
// the pages and uploads to write, what the uploads written back add to the
// wiki, the tasks to put back (taskUndoPlan: whether each still is as the
// changes left it is asked when it is written, under the task files' lock)
// and what the undo will say it did. Making it writes nothing, so it can
// be looked at; applyUndo does it.
type undoPlan struct {
	commits []undoCommit
	Steps   []undoStep
	Grows   int64
	Tasks   []*tasklogic.TaskUndo
	Done    *history.Undone
	parents map[string]storage.Version // of a change, its first parent: what was before it (parentOf)
	unread  string                     // an upload whose bytes from before the history couldn't give as they were written (its body)
}

// parentOf: the version before the change sha (its first parent), asked
// of the history once per change; an error where it has none (the
// first) or the history couldn't say.
func (p *undoPlan) parentOf(ctx context.Context, h storage.History, sha string) (storage.Version, error) {
	if v, ok := p.parents[sha]; ok {
		return v, nil
	}
	c, err := h.Change(ctx, storage.Version(sha))
	if err != nil {
		return "", err
	}
	if len(c.Parents) == 0 {
		return "", errors.New(mdtext.RunePrefix(sha, 7) + " has no version before it")
	}
	if p.parents == nil {
		p.parents = map[string]storage.Version{}
	}
	p.parents[sha] = c.Parents[0]
	return c.Parents[0], nil
}

// before: the page rel as it was before the change sha (its line ends
// "\n", TextAt); an error where it can't be read (never an empty text in
// its place).
func (p *undoPlan) before(cn *Content, sha, rel string) (string, error) {
	h, parent, err := p.parentIn(cn, sha)
	if err != nil {
		return "", err
	}
	return h.TextAt(context.Background(), parent, rel)
}

// parentIn: the history, and what was before the change sha in it.
func (p *undoPlan) parentIn(cn *Content, sha string) (storage.History, storage.Version, error) {
	h := cn.HistoryStore()
	parent, err := p.parentOf(context.Background(), h, sha)
	return h, parent, err
}

// shas: the changes, by their commits.
func (p *undoPlan) shas() []string {
	shas := make([]string, len(p.commits))
	for i, c := range p.commits {
		shas[i] = c.sha
	}
	return shas
}

// message: the undo's commit message, without what the door adds to it.
func (p *undoPlan) Message() string {
	if len(p.commits) == 1 {
		return commitwords.ChangeUndone.Say(mdtext.RunePrefix(p.commits[0].sha, 7), p.commits[0].subject)
	}
	shas := p.shas()
	for i, sha := range shas {
		shas[i] = mdtext.RunePrefix(sha, 7)
	}
	return commitwords.ChangesUndone.Say(strconv.Itoa(len(p.commits)), strings.Join(shas, " "))
}

// file: the page or upload rel in the plan: nothing but the changes asked
// for changed it since the oldest of them, nothing in it is uncommitted,
// and then what it was before that one (page, upload).
func (p *undoPlan) file(cn *Content, a *undoAsk, rel string, history history.FileHistory, dirty uncommitted) error {
	slug, path := strings.TrimSuffix(rel, ".md"), filepath.Join(cn.Cfg.Data, rel)
	at, isUpload := a.uploads[rel]
	var now *storage.FileInfo // an upload as it is now (Files.Stat), nil: not there
	if isUpload {
		slug = rel // what the refusals name
		info, err := cn.undoUploadNow(at, rel)
		if err != nil {
			return err
		}
		now = info
	}
	ours := a.How[rel]
	last, err := cn.undoLastOf(history, rel, len(ours))
	if err != nil {
		return err
	}
	for _, sha := range last {
		if _, is := ours[sha]; !is {
			return refusal.RefuseAs(refusal.RefusedConflict, msgUndoChangedSince, slug)
		}
	}
	if len(last) != len(ours) {
		return refusal.RefuseAs(refusal.RefusedConflict, msgUndoHistoryLost, slug)
	}
	if held, err := dirty.has(cn, rel, path); err != nil {
		return err
	} else if held {
		if isUpload {
			return refusal.RefuseAs(refusal.RefusedConflict, msgUndoFileUncommitted, rel)
		}
		return refusal.RefuseAs(refusal.RefusedConflict, msgUndoPageUncommitted, slug)
	}
	oldest := last[len(last)-1]
	if isUpload {
		return p.upload(cn, rel, path, last[0], oldest, ours[oldest] == 'A', now)
	}
	return p.page(cn, rel, path, oldest, ours[oldest] == 'A')
}

// undoUploadNow: the upload rel of the place at as it is now, as the
// store has it (Files.Stat: no link on the way or at its place), nil
// where it isn't there; a refusal for a name no upload of it can have,
// and for what the store can't look at (logged), never "not there".
func (cn *Content) undoUploadNow(at place.Place, rel string) (*storage.FileInfo, error) {
	if kept, ok := cn.UploadPath(at, pagefiles.BaseName(rel)); !ok || kept != rel {
		return nil, refusal.Refuse(msgUndoNotAnUpload, rel)
	}
	info, err := cn.FileStore().Stat(context.Background(), rel)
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
func (p *undoPlan) upload(cn *Content, rel, path, newest, oldest string, added bool, now *storage.FileInfo) error {
	s := undoStep{Slug: rel, Path: path, upload: rel, newest: newest}
	var size int64
	if now != nil {
		s.at, size = now.At, now.Size
	}
	if added {
		if now == nil {
			return nil
		}
		p.Steps = append(p.Steps, s)
		p.Done.FilesGone = append(p.Done.FilesGone, rel)
		return nil
	}
	h, parent, err := p.parentIn(cn, oldest)
	if err == nil {
		s.size, err = h.SizeAt(context.Background(), parent, rel)
	}
	if err != nil {
		oplog.Logf("an undo can't read %s before %s: %v", rel, mdtext.RunePrefix(oldest, 7), err)
		return refusal.RefuseAs(refusal.RefusedConflict, msgUndoFileUnreadable, rel)
	}
	if now != nil {
		same, err := h.SameAt(context.Background(), parent, rel)
		if err != nil {
			oplog.Logf("an undo can't compare %s with it before %s: %v", rel, mdtext.RunePrefix(oldest, 7), err)
			return refusal.RefuseAs(refusal.RefusedConflict, msgUndoFileUnreadable, rel)
		}
		if same {
			return nil
		}
	}
	s.body = func(w io.Writer) error {
		to := &undoBodyWriter{to: w}
		if err := h.CopyAt(context.Background(), parent, rel, to); err != nil {
			if to.err == nil { // the history's side: a write failure is no unread file
				p.unread = cmp.Or(p.unread, rel)
			}
			return err
		}
		return nil
	}
	p.Steps = append(p.Steps, s)
	p.Grows += s.size - size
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
func (p *undoPlan) page(cn *Content, rel, path, oldest string, made bool) error {
	slug := strings.TrimSuffix(rel, ".md")
	current, at, err := cn.currentPageAt(context.Background(), slug)
	if err != nil {
		return err
	}
	if made {
		if current == nil {
			return nil
		}
		if cn.IsProtected(slug) {
			return refusal.RefuseAs(refusal.RefusedProtected, msgPageHomeNotDeleted, slug)
		}
		p.Steps = append(p.Steps, undoStep{Slug: slug, Path: path, at: at})
		p.Done.Gone = append(p.Done.Gone, slug)
		return nil
	}
	before, err := p.before(cn, oldest, rel)
	if err != nil {
		oplog.Logf("an undo can't read %s before %s: %v", rel, mdtext.RunePrefix(oldest, 7), err)
		return refusal.RefuseAs(refusal.RefusedConflict, msgUndoTextUnreadable, slug)
	}
	if current != nil && *current == before {
		return nil
	}
	p.Steps = append(p.Steps, undoStep{Slug: slug, Path: path, Text: &before, at: at})
	p.Done.Back = append(p.Done.Back, slug)
	return nil
}

// undoStampNow: the stamp step s's file has now (a page's, an upload's
// by the store's Files.Stat); the zero one where it isn't there.
func (cn *Content) undoStampNow(s undoStep) (storage.Stamp, error) {
	if s.upload == "" {
		return cn.pageStamp(s.Slug)
	}
	info, err := cn.FileStore().Stat(context.Background(), s.upload)
	return info.At, err
}

// uploadsAsLeft: ApplyUndo's check that each upload of
// plan is still as these changes left it (refused where one changed
// since, or holds what isn't committed, or git can't say).
func (cn *Content) uploadsAsLeft(plan *undoPlan, uploads int) error {
	history, dirty, err := cn.undoLookups(plan.shas(), uploads)
	if err != nil {
		return err
	}
	for _, s := range plan.Steps {
		if s.upload == "" {
			continue
		}
		held, err := dirty.has(cn, s.upload, s.Path)
		if err != nil {
			return err
		}
		last, err := cn.undoLastOf(history, s.upload, 1)
		if err != nil {
			return err
		}
		if len(last) != 1 || last[0] != s.newest || held {
			return refusal.RefuseAs(refusal.RefusedConflict, msgUndoChangedSince, s.upload)
		}
	}
	return nil
}

// undoBatch: from how many files on an undo asks the history about all of
// them at once (undoFilesSince, Unversioned) rather than file by file: an import
// undone is thousands of files, two git processes each; an old change of
// a few files would have its log read from it to HEAD for nothing.
const undoBatch = 20

// undoLookups: how UndoChangesOp asks, for files of the changes shas,
// what changed each since and whether it holds what isn't committed: at
// once for more than undoBatch files, else file by file (nil history,
// nil set). Where the history can't say what changed since or what isn't
// committed, an error: the undo is refused, nothing written (it would
// write over that text).
func (cn *Content) undoLookups(shas []string, files int) (history.FileHistory, uncommitted, error) {
	if files <= undoBatch {
		return nil, nil, nil
	}
	h := cn.HistoryStore()
	ctx := context.Background()
	since, err := undoFilesSince(ctx, h, shas)
	if err != nil {
		return nil, nil, err
	}
	held, err := h.Unversioned(ctx, storage.UnversionedAsk{In: storage.Whole()})
	if err != nil {
		return nil, nil, pendingUnknown(err)
	}
	set := uncommitted{}
	for _, u := range held {
		set[u.Rel] = true
	}
	return since, set, nil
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
func (cn *Content) undoLastOf(since history.FileHistory, rel string, n int) ([]string, error) {
	if since != nil {
		last := since[rel]
		return last[:min(n, len(last))], nil
	}
	h := cn.HistoryStore()
	var last []string
	err := h.Log(context.Background(), storage.LogAsk{Rel: rel, Max: n}, func(c storage.Change) bool {
		last = append(last, string(c.ID))
		return true
	})
	if err != nil {
		return nil, err
	}
	return last, nil
}
